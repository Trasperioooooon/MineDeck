// 服务器详情页各标签从旧界面挪过来的回归用例：覆盖常用设置/全部配置/启动与内存/定时任务/玩家/世界与备份/扩展三子页。
// 重点盯会丢改动、跨窗口互相覆盖、越权操作、发错请求体、拦不住危险或非法提交、看不到报错的行为；
// 挪的时候查出新界面自己的一些毛病，修好以后用例也并在这里（2026-12-21）。
"use strict";

const instUrl = (name, tail) => `#/inst/${encodeURIComponent(name)}/${tail}`;
const SURV = "生存服 · 朋友";
const PACK = "机械动力整合包";
const VAN = "原版快照测试";
const PROXY = "群组代理";

const CP_INSTALLED = {
  minedeck_companion: { state: "ok", version: "0.2.0", files: [{ file: "minedeck-companion-forge-1.20.1-0.2.0.jar", version: "0.2.0", keep: true }] },
  playerengine: { state: "ok", version: "1.20.1-1.4.0", files: [{ file: "playerengine-forge-1.20.1-1.4.0.jar", version: "1.20.1-1.4.0", keep: true }] },
  architectury: { state: "ok", version: "9.2.14", files: [{ file: "architectury-9.2.14-forge.jar", version: "9.2.14", keep: true }] },
};

const WI_STUCK = {
  busy: "上次换地图没能自动恢复，服务器已暂停启动。请到「世界与备份 → 换地图」里查看恢复步骤",
  points: [{
    id: "w9aa10001", state: "stuck", created: "2026-11-12T20:10:00+08:00",
    source: "SkyCity.zip", candidate: "天空之城", levelName: "world",
    hasOld: true, oldBytes: 5e8, keptBytes: 0, canReturn: false,
    error: "rename world: Access is denied.",
    stuck: ["D:\\MineDeck\\servers\\create-pack\\world", "D:\\MineDeck\\servers\\create-pack\\.minedeck\\world-import\\w9aa10001\\old\\world"],
  }],
};

const apiHeaders = { "X-Token": "mock", "Content-Type": "application/json" };

async function apiJson(t, path, init) {
  const r = await fetch(t.url(path), { headers: apiHeaders, ...init });
  const j = await r.json();
  if (!r.ok || !j.ok) throw new Error(`接口 ${path} 失败：HTTP ${r.status} ${JSON.stringify(j)}`);
  return j.data;
}

function watchReqs(page, pred) {
  const list = [];
  page.on("request", req => {
    const u = new URL(req.url());
    const pathname = decodeURIComponent(u.pathname);
    if (!pred(req, pathname, u)) return;
    let body = null;
    try { body = req.postData() ? JSON.parse(req.postData()) : null; } catch { body = req.postData(); }
    list.push({ method: req.method(), path: pathname, query: u.search, body, response: () => req.response() });
  });
  return list;
}

// request 事件只表示请求已发出。两边都保存成功后才能读回配置，避免 GET 先于 PUT 完成。
async function waitForSaves(...writes) {
  await Promise.all(writes.map(async write => {
    const res = await write.response();
    if (!res?.ok()) throw new Error(`保存 ${write.path} 失败（${res?.status() ?? "无响应"}）`);
  }));
}

async function openSecondPage(t, hash) {
  const p = await t.ctx.newPage();
  p.setDefaultTimeout(5000);
  p.on("pageerror", e => t.errors.push(String(e.stack || e.message)));
  p.on("console", m => { if (m.type() === "error") t.errors.push("控制台：" + m.text()); });
  await p.goto(t.url("/" + hash));
  return p;
}

function fakeZip(name) {
  return { name, mimeType: "application/zip", buffer: Buffer.concat([Buffer.from("PK\u0003\u0004"), Buffer.alloc(4096, 1)]) };
}

module.exports = {
  "仿真伙伴禁打名单：覆盖连接状态时也检查合并上限，失败不写其他设置": async t => {
    const path = `/api/instances/${encodeURIComponent(PACK)}/companion/settings`;
    const put = b => fetch(t.url(path), { method: "PUT", headers: apiHeaders, body: JSON.stringify(b) });
    await t.state({ stage4: { active: true, companionLink: { [PACK]: { state: "waiting" } } } });
    const full = Array.from({ length: 64 }, (_, i) => `example:mob${i}`);
    const init = await (await put({ maxCompanions: 3, attackDeny: full })).json();
    t.eq(init.data.link.state, "waiting", "仍按指定连接状态显示");
    for (const delta of [{ addAttackDeny: ["pig"] }, { removeAttackDeny: ["Bad Mob"] }]) {
      const r = await put({ ...delta, maxCompanions: 5 });
      t.eq(r.status, 400, "无效改动整次拒绝");
      t.eq(t.mock.state.cp.insts[PACK].settings.maxCompanions, 3, "上限没有被改");
      t.eq(t.mock.state.cp.insts[PACK].settings.attackDeny, full, "名单没有被改");
    }
    const next = await (await put({ removeAttackDeny: [full[0]], addAttackDeny: ["pig", "minecraft:pig"] })).json();
    t.eq(next.data.settings.attackDeny, [...full.slice(1), "minecraft:pig"], "先删后加、补全 ID 后去重");
    const reset = await (await put({ denyDefault: true, attackDeny: [], addAttackDeny: ["pig"] })).json();
    t.eq(reset.data.settings.attackDeny, reset.data.settings.defaultDeny, "恢复默认优先");
    t.eq(reset.data.settings.attackDenyDefault, true, "恢复默认标志");
  },

  "AI 伙伴禁打名单：两个页面各自加删，保存期间的修改留到下一次": async t => {
    const url = instUrl(PACK, "ext/companion");
    const settings = { enabled: true, exists: true, attackDeny: ["minecraft:cow", "minecraft:sheep", "minecraft:pig"], attackDenyDefault: false };
    await t.state({ cp: { reset: true, inst: { [PACK]: { mods: CP_INSTALLED, settings } } } });
    const a = await t.open(url), b = await openSecondPage(t, url);
    const add = async (page, id) => {
      const input = page.locator('input[aria-label="添加禁止攻击的生物"]');
      await input.fill(id);
      await input.press("Enter");
    };
    const remove = (page, id) => page.click(`button[aria-label="移除 minecraft:${id}"]`);
    const saved = () => t.mock.state.cp.insts[PACK].settings.attackDeny;
    const requests = watchReqs(b, (r, path) => r.method() === "PUT" && path.endsWith("/companion/settings"));
    for (const p of [a, b]) await p.click('.ex-cpn .ex-top [data-value="set"]');
    // 两个页面都改完了才依次保存，保证 B 还在用旧草稿。
    await remove(a, "cow");
    await add(a, "goat");
    await remove(b, "sheep");
    await add(b, "wolf");
    await a.click(".k-sbar-save");
    await t.until(() => saved().includes("minecraft:goat"), "A 已保存");

    await t.state({ holdReq: { method: "PUT", path: `/api/instances/${PACK}/companion/settings` } });
    try {
      await b.click(".k-sbar-save");
      await t.until(() => t.mock.state.heldReqs?.length === 1, "已按住 B 的保存请求");
      await remove(b, "pig");
      await add(b, "example:pet");
    } finally { await t.state({ releaseHold: true }); }
    await t.until(() => saved().includes("minecraft:wolf"), "B 已保存");
    t.eq(saved(), ["minecraft:pig", "minecraft:goat", "minecraft:wolf"], "A 加的仍在、删的没有回来");
    t.eq(requests[0].body, { removeAttackDeny: ["minecraft:sheep"], addAttackDeny: ["minecraft:wolf"] }, "只提交 B 动过的条目");
    await b.waitForSelector('.ex-chip[data-id="minecraft:goat"]');
    t.eq(await b.locator(".ex-chip[data-id]").evaluateAll(els => els.map(e => e.dataset.id)), ["minecraft:goat", "minecraft:wolf", "example:pet"], "途中加删保留，别处的修改也在");
    await b.click(".k-sbar-save");
    await t.until(() => saved().includes("example:pet"), "第二次保存生效");
    t.eq(requests[1].body, { removeAttackDeny: ["minecraft:pig"], addAttackDeny: ["example:pet"] }, "只补交途中加删");
    t.eq(saved(), ["minecraft:goat", "minecraft:wolf", "example:pet"], "最终名单");
  },

  "常用设置：原来配置里没有的项填上保存后再清空，清空也会发出去": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(instUrl(SURV, "settings/common"), {
      setup: async ctx => {
        await ctx.route("**/properties", async route => {
          if (route.request().method() !== "GET") return route.continue();
          const resp = await route.fetch();
          const j = await resp.json();
          j.data.pairs = (j.data.pairs || []).filter(p => p.key !== "resource-pack");
          await route.fulfill({ response: resp, json: j });
        });
      },
    });
    await page.waitForSelector('.st-f[data-k="resource-pack"] input');
    const puts = watchReqs(page, (r, p) => r.method() === "PUT" && p.endsWith("/properties"));

    const rpIn = page.locator('.st-f[data-k="resource-pack"] input');
    await rpIn.fill("https://example.com/pack.zip");
    await page.click(".st-cm .k-sbar-save");
    await t.until(() => puts.length === 1, "首次保存 resource-pack 发出 PUT");
    await t.until(async () => !(await page.locator(".st-cm .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "首次保存后保存条恢复干净");
    t.eq(puts[0].body.pairs, [{ key: "resource-pack", value: "https://example.com/pack.zip" }], "首次保存只发 resource-pack");

    await rpIn.fill("");
    await t.until(async () => await page.locator(".st-cm .k-sbar").evaluate(el => el.classList.contains("is-dirty")), "清空后保存条变脏");
    await page.click(".st-cm .k-sbar-save");
    await t.until(() => puts.length === 2, "清空后保存再次发出 PUT");
    await t.until(async () => !(await page.locator(".st-cm .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "清空保存后保存条恢复干净");
    t.eq(puts[1].body.pairs, [{ key: "resource-pack", value: "" }], "清空的那一下也把空串发出去");
  },

  "常用设置、全部配置：只提交本页改过的项，两个窗口同开时不拿旧值盖回另一边": async t => {
    await t.state({ stage4: { active: true } });
    const pa = await t.open(instUrl(SURV, "settings/common"));
    const pb = await openSecondPage(t, instUrl(SURV, "settings/common"));
    await Promise.all([
      pa.waitForSelector('.st-f[data-k="difficulty"] .k-seg-opt'),
      pb.waitForSelector('.st-f[data-k="max-players"] .k-step'),
    ]);
    const putsA = watchReqs(pa, (r, p) => r.method() === "PUT" && p.endsWith("/properties"));
    const putsB = watchReqs(pb, (r, p) => r.method() === "PUT" && p.endsWith("/properties"));

    // A 改难度并保存：只发 difficulty
    const targetDiff = await pa.evaluate(() => {
      const opts = [...document.querySelectorAll('.st-f[data-k="difficulty"] .k-seg-opt')];
      const next = opts.find(o => !o.classList.contains("is-on"));
      return next ? next.dataset.value : "";
    });
    t.ok(!!targetDiff, "存在可切换的其他难度选项");
    await pa.click(`.st-f[data-k="difficulty"] .k-seg-opt[data-value="${targetDiff}"]`);
    await pa.click(".st-cm .k-sbar-save");
    await t.until(() => putsA.length === 1, "A 提交 PUT /properties");
    t.eq(putsA[0].body.pairs, [{ key: "difficulty", value: targetDiff }], "常用设置 A 只发改过的 difficulty");

    // B（开得早，难度还是旧的）只改人数并保存：只发 max-players，不拿旧难度盖回
    await pb.locator('.st-f[data-k="max-players"] .k-step button').last().click();
    const wantMax = (await pb.textContent('.st-f[data-k="max-players"] .k-step-val')).replace(/[^\d]/g, "");
    await pb.click(".st-cm .k-sbar-save");
    await t.until(() => putsB.length === 1, "B 提交 PUT /properties");
    t.eq(putsB[0].body.pairs, [{ key: "max-players", value: wantMax }], "常用设置 B 只发 max-players 不带旧难度");

    await waitForSaves(putsA[0], putsB[0]);
    let props = await apiJson(t, `/api/instances/${encodeURIComponent(SURV)}/properties`);
    const map1 = Object.fromEntries(props.pairs.map(x => [x.key, x.value]));
    t.eq(map1.difficulty, targetDiff, "后端保留 A 改过的 difficulty");
    t.eq(map1["max-players"], wantMax, "后端保留 B 改过的 max-players");

    // 保存收尾以前还算没保存的修改，这时换页会先弹框问
    for (const p of [pa, pb]) await p.waitForSelector('.st-cm .k-sbar-note:has-text("已保存")');

    // 全部配置双窗口同样只发本页改过的那一项
    await pa.goto(t.url("/" + instUrl(SURV, "settings/raw")));
    await pb.goto(t.url("/" + instUrl(SURV, "settings/raw")));
    await Promise.all([
      pa.waitForSelector('.rw-row[data-k="pvp"] .k-seg-opt'),
      pb.waitForSelector('.rw-row[data-k="view-distance"] input.rw-v'),
    ]);
    await pa.click('.rw-row[data-k="pvp"] .k-seg-opt[data-value="false"]');
    await pa.click(".rw .k-sbar-save");
    await t.until(() => putsA.length === 2, "全部配置 A 提交 PUT /properties");
    t.eq(putsA[1].body.pairs, [{ key: "pvp", value: "false" }], "全部配置 A 只发 pvp");

    await pb.fill('.rw-row[data-k="view-distance"] input.rw-v', "12");
    await pb.click(".rw .k-sbar-save");
    await t.until(() => putsB.length === 2, "全部配置 B 提交 PUT /properties");
    t.eq(putsB[1].body.pairs, [{ key: "view-distance", value: "12" }], "全部配置 B 只发 view-distance 不带旧 pvp");

    await waitForSaves(putsA[1], putsB[1]);
    props = await apiJson(t, `/api/instances/${encodeURIComponent(SURV)}/properties`);
    const map2 = Object.fromEntries(props.pairs.map(x => [x.key, x.value]));
    t.eq(map2.pvp, "false", "全部配置后端保留 A 的 pvp");
    t.eq(map2["view-distance"], "12", "全部配置后端保留 B 的 view-distance");
  },

  "常用设置：未保存切标签会拦截并保留改动，保存后不再拦截，运行中点立即重启会过确认并发重启": async t => {
    await t.state({ stage4: { active: true }, inst: { name: SURV, status: "running", onlineCount: 3 } });
    const page = await t.open(instUrl(SURV, "settings/common"));
    await page.waitForSelector('.st-f[data-k="server-port"] .st-in');
    const restarts = watchReqs(page, (r, p) => r.method() === "POST" && p.endsWith("/restart"));

    const portIn = page.locator('.st-f[data-k="server-port"] .st-in');
    await portIn.fill("25568");
    await page.click('.in-tab[data-tab="players"]');
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="cancel"]');
    await t.until(async () => (await page.locator("#dialogs .k-mask:not(.is-leave)").count()) === 0, "取消离开关闭弹窗");
    t.ok(decodeURIComponent(await page.evaluate(() => location.hash)).endsWith("/settings/common"), "取消后仍停留在常用设置");
    t.eq(await portIn.inputValue(), "25568", "取消离开后未保存改动仍在");

    await page.click(".st-cm .k-sbar-save");
    await t.until(async () => !(await page.locator(".st-cm .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "保存后保存条变干净");
    await page.waitForSelector('.st-cm .st-sbar-re:has-text("立即重启")');

    // 点立即重启：有在线玩家时先弹危险确认框（默认聚焦取消），确认后发 /restart
    await page.click('.st-cm .st-sbar-re:has-text("立即重启")');
    await page.waitForSelector("#dialogs .k-dlg");
    t.eq(await page.evaluate(() => document.activeElement?.textContent.trim()), "取消", "有在线玩家重启确认框默认聚焦取消");
    await page.click('#dialogs [data-key="cancel"]');
    await t.until(async () => (await page.locator("#dialogs .k-mask:not(.is-leave)").count()) === 0, "取消重启关闭弹窗");
    t.eq(restarts.length, 0, "取消重启不发 /restart");

    await page.click('.st-cm .st-sbar-re:has-text("立即重启")');
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => restarts.length === 1, "确认后发出 POST /restart");
    await t.until(async () => (await page.locator(".st-cm .st-sbar-re").count()) === 0, "发起重启后收起立即重启按钮");

    // 已干净状态切标签不再拦截
    await page.click('.in-tab[data-tab="players"]');
    await page.waitForSelector(".pl");
    t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "保存干净后切标签不再弹出拦截框");
  },

  "常用设置：游戏规则开关优先按世界存档显示，1.21.10 发驼峰规则名、1.21.11 起发下划线规则名": async t => {
    await t.state({
      stage4: { active: true },
      inst: { name: VAN, mc: "26.2", status: "starting", gamerules: { pvp: "false", "allow-nether": "true", "enable-command-block": "true", "spawn-monsters": "false" } },
    });
    const page = await t.open(instUrl(VAN, "settings/common"));
    await page.waitForSelector('.st-sw-wrap[data-gr="pvp"] .k-sw');
    t.eq(await page.getAttribute('.st-sw-wrap[data-gr="pvp"] .k-sw', "aria-checked"), "false", "存档中 pvp=false 覆盖 server.properties 默认 true");
    t.eq(await page.getAttribute('.st-sw-wrap[data-gr="enable-command-block"] .k-sw', "aria-checked"), "true", "存档中 enable-command-block=true 覆盖默认 false");
    t.eq(await page.getAttribute('.st-sw-wrap[data-gr="spawn-monsters"] .k-sw', "aria-checked"), "false", "存档中 spawn-monsters=false 覆盖默认 true");

    // 1.21.10 运行中：发正式版驼峰规则名
    await t.state({
      inst: { name: VAN, mc: "1.21.10", status: "running", gamerules: { pvp: "true", "allow-nether": "true", "enable-command-block": "false", "spawn-monsters": "true" } },
      commands: [],
    });
    const p10 = await t.open(instUrl(VAN, "settings/common"));
    await p10.waitForSelector('.st-sw-wrap[data-gr="enable-command-block"] .k-sw');
    await p10.click('.st-sw-wrap[data-gr="enable-command-block"] .k-sw');
    await p10.click('.st-sw-wrap[data-gr="allow-nether"] .k-sw');
    await p10.click('.st-sw-wrap[data-gr="spawn-monsters"] .k-sw');
    await t.until(() => (t.mock.state.commands || []).length === 3, "1.21.10 发出 3 条 /gamerule 命令");
    t.eq(t.mock.state.commands, [
      { inst: VAN, cmd: "gamerule commandBlocksEnabled true" },
      { inst: VAN, cmd: "gamerule allowEnteringNetherUsingPortals false" },
      { inst: VAN, cmd: "gamerule spawnMonsters false" },
    ], "1.21.10 发送驼峰规则名");

    // 1.21.11 运行中：发下划线规则名
    await t.state({
      inst: { name: VAN, mc: "1.21.11", status: "running", gamerules: { pvp: "true", "allow-nether": "true", "enable-command-block": "false", "spawn-monsters": "true" } },
      commands: [],
    });
    const p11 = await t.open(instUrl(VAN, "settings/common"));
    await p11.waitForSelector('.st-sw-wrap[data-gr="enable-command-block"] .k-sw');
    await p11.click('.st-sw-wrap[data-gr="enable-command-block"] .k-sw');
    await p11.click('.st-sw-wrap[data-gr="allow-nether"] .k-sw');
    await p11.click('.st-sw-wrap[data-gr="spawn-monsters"] .k-sw');
    await p11.click('.st-sw-wrap[data-gr="pvp"] .k-sw');
    await t.until(() => (t.mock.state.commands || []).length === 4, "1.21.11 发出 4 条 /gamerule 命令");
    t.eq(t.mock.state.commands, [
      { inst: VAN, cmd: "gamerule command_blocks_work true" },
      { inst: VAN, cmd: "gamerule allow_entering_nether_using_portals false" },
      { inst: VAN, cmd: "gamerule spawn_monsters false" },
      { inst: VAN, cmd: "gamerule pvp false" },
    ], "1.21.11 发送下划线规则名");
  },

  "启动与内存：一边改了 JVM 参数，另一边只改内存就只发内存，两边改动在后端都保留": async t => {
    await t.state({ stage4: { active: true } });
    const pa = await t.open(instUrl(PACK, "settings/jvm"));
    const pb = await openSecondPage(t, instUrl(PACK, "settings/jvm"));
    await Promise.all([
      pa.waitForSelector(".st-jv .st-jr"),
      pb.waitForSelector(".st-jv .mg-pre"),
    ]);
    const putsA = watchReqs(pa, (r, p) => r.method() === "PUT" && p.endsWith("/settings"));
    const putsB = watchReqs(pb, (r, p) => r.method() === "PUT" && p.endsWith("/settings"));

    // A 删除原有 -XX:+UseG1GC 并添加 -XX:+UseZGC -> 只发 extraJvm 不发 xmxMb
    await pa.click('.st-jr:has-text("-XX:+UseG1GC") .st-jx');
    await t.until(async () => (await pa.locator(".st-jr").count()) === 0, "A 删除原有参数");
    await pa.fill(".st-jadd input", "-XX:+UseZGC");
    await pa.press(".st-jadd input", "Enter");
    await pa.click(".st-jv .k-sbar-save");
    await t.until(() => putsA.length === 1, "A 发出 PUT /settings");
    t.eq(putsA[0].body, { extraJvm: ["-XX:+UseZGC"] }, "A 只发参数，不带 xmxMb");

    // B（早先打开）只改内存为 4 GB -> 只发 xmxMb 不带 extraJvm，也不误报自动补回
    await pb.click('.mg-pre button:has-text("4 GB")');
    await pb.click(".st-jv .k-sbar-save");
    await t.until(() => putsB.length === 1, "B 发出 PUT /settings");
    await t.until(async () => !(await pb.locator(".st-jv .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "B 保存完成");
    t.eq(putsB[0].body, { xmxMb: 4096 }, "B 只发内存，不携带过期的 extraJvm");
    const bToast = await pb.textContent("#toasts");
    t.ok(!bToast.includes("补回"), "只改内存时不误报自动补回：" + bToast);

    await waitForSaves(putsA[0], putsB[0]);
    const inst = t.mock.state.instances.find(x => x.name === PACK);
    t.eq(inst.extraJvm, ["-XX:+UseZGC"], "后端保留 A 保存的 JVM 参数");
    t.eq(inst.xmxMb, 4096, "后端保留 B 保存的内存大小");
  },

  "启动与内存：删掉老版本 log4shell 防护参数后预览与保存都会补回并回显，非官方同名配置保存时不强加引用并提示等于没防": async t => {
    const FIX = ["-Dlog4j2.formatMsgNoLookups=true", "-Dlog4j.configurationFile=log4j2_112-116.xml"];
    await t.state({ legacy: { name: PACK, mc: "1.16.5", extraJvm: ["-XX:+UseG1GC", ...FIX], forceFlags: FIX } });
    const page = await t.open(instUrl(PACK, "settings/jvm"));
    await page.waitForSelector(".st-jv .st-jr");
    const argsOf = () => page.$$eval(".st-jr .st-jt", els => els.map(e => e.textContent.trim()));

    // 手动删光现有三条参数，只填 -XX:+UseZGC
    for (let i = 0; i < 3; i++) {
      const before = await page.locator(".st-jr").count();
      await page.locator(".st-jr .st-jx").first().click();
      await t.until(async () => (await page.locator(".st-jr").count()) === before - 1, "删除一条参数");
    }
    await page.fill(".st-jadd input", "-XX:+UseZGC");
    await page.press(".st-jadd input", "Enter");

    // 预览浮层展示后端自动补回的两条 log4shell 参数
    await page.click('.st-hb[data-act="preview"]');
    await page.waitForSelector(".st-pvp .st-pvt .st-a");
    const pv = await page.textContent(".st-pvp .st-pvt");
    t.ok(pv.includes("-XX:+UseZGC") && FIX.every(f => pv.includes(f)), "预览展示后端补齐的 log4shell 参数：" + pv);
    await page.keyboard.press("Escape");

    // 保存后前端回显后端补回的参数并恢复干净状态
    await page.click(".st-jv .k-sbar-save");
    await t.until(async () => !(await page.locator(".st-jv .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "保存后恢复干净");
    t.eq(await argsOf(), ["-XX:+UseZGC", ...FIX], "保存后页面回显后端补回的 log4shell 参数");

    // 非官方同名日志配置：保存时不强加引用，并弹出等于没防提示
    await t.state({
      legacy: {
        name: PACK, mc: "1.16.5",
        extraJvm: ["-Dlog4j2.formatMsgNoLookups=true"],
        forceFlags: FIX, customLog4jXml: "log4j2_112-116.xml",
      },
    });
    const p2 = await t.open(instUrl(PACK, "settings/jvm"));
    await p2.waitForSelector(".st-jv .st-jr");
    await p2.fill(".st-jadd input", "-XX:+UseG1GC");
    await p2.press(".st-jadd input", "Enter");
    await p2.click(".st-jv .k-sbar-save");
    await t.until(async () => (await p2.textContent("#toasts")).includes("等于没防"), "保存非官方日志配置时提示等于没防");
    const savedArgs = await p2.$$eval(".st-jr .st-jt", els => els.map(e => e.textContent.trim()));
    t.ok(!savedArgs.includes("-Dlog4j.configurationFile=log4j2_112-116.xml"), "非官方日志配置不强加官方引用：" + JSON.stringify(savedArgs));
  },

  "启动与内存：缺 Java 时页头警告带路且下拉标红，换本机已有 Java 带路径、换需下载版本不带路径并在页内完成": async t => {
    await t.state({
      stage4: { active: true },
      inst: { name: PACK, javaMissing: true, javaPath: "C:\\Gone\\jdk-17\\bin\\java.exe" },
    });
    const page = await t.open(instUrl(PACK, "console"));
    await page.waitForSelector(".in-ntc");
    const ntcText = await page.textContent(".in-ntc");
    t.ok(ntcText.includes("未找到该服务器配置的 Java"), "页头常驻提示显示缺少 Java：" + ntcText);
    await page.click('.in-ntc .k-btn:has-text("更换 Java")');
    await page.waitForSelector(".st-jv .st-java");
    t.ok(decodeURIComponent(await page.evaluate(() => location.hash)).endsWith("/settings/jvm"), "点击更换 Java 跳到启动与内存");
    t.ok(await page.locator(".st-java").evaluate(el => el.classList.contains("is-bad")), "丢失 Java 按钮标红");
    t.ok((await page.textContent(".st-java")).includes("未找到"), "缺失 Java 标注未找到");

    const javaPuts = watchReqs(page, (r, p) => r.method() === "PUT" && p.endsWith("/java"));
    // 换成系统扫描到的 Java 21 -> 带 path 保存
    await page.click(".st-java");
    await page.waitForSelector('.st-jmenu .st-jit[data-jkey^="scanned:"]');
    const scanned21 = page.locator('.st-jmenu .st-jit[data-jkey^="scanned:"][data-major="21"]');
    t.eq(await scanned21.count(), 1, "下拉列出本机已安装的 Java 21");
    await scanned21.click();
    await page.click(".st-jv .k-sbar-save");
    await t.until(() => javaPuts.length === 1, "保存系统已有 Java 发出 PUT /java");
    t.eq(javaPuts[0].body.major, 21, "换系统 Java 发 major=21");
    t.ok(String(javaPuts[0].body.path || "").includes("jdk-21.0.4"), "换系统已有 Java 带上实际路径：" + JSON.stringify(javaPuts[0].body));
    await t.until(async () => !(await page.locator(".st-jv .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "换系统 Java 后恢复干净");

    // 换成本机没有、需要下载的 Java 25 -> 不带 path，页内轮询 task-java 完成
    await page.click(".st-java");
    await page.waitForSelector('.st-jmenu .st-jit[data-jkey="dl:25"]');
    await page.click('.st-jmenu .st-jit[data-jkey="dl:25"]');
    await page.click(".st-jv .k-sbar-save");
    await t.until(() => javaPuts.length === 2, "保存需下载 Java 发出 PUT /java");
    t.eq(javaPuts[1].body, { major: 25 }, "下载版 Java 只发 major 不带 path");
    await t.until(async () => !(await page.locator(".st-jv .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "下载任务完成后保存条恢复干净");

    // 后端不再报 javaMissing 后，页头警告消失
    await t.state({ inst: { name: PACK, javaMissing: false } });
    await t.until(async () => !(await page.textContent(".in-head")).includes("未找到该服务器配置的 Java"), "换好后页头缺少 Java 警告消失", 6000);
  },

  "再取程序信息失败时：Linux 启动与内存页仍提示 run.sh 且无打开文件夹，Windows 本机仍提示 run.bat 且保留打开文件夹": async t => {
    t.allowErrors = true; // 主动中断后续 /api/app 请求，末尾核对无未捕获脚本错

    const probe = async (statePatch, pickSource) => {
      await t.state(statePatch);
      let initDone = false;
      const page = await t.open("#/settings/download", {
        setup: async ctx => {
          await ctx.route("**/api/app", async route => {
            if (!initDone) initDone = true;
            return route.continue();
          });
        },
      });
      await page.waitForSelector('.sd-f[data-line="source"] .k-seg-opt');
      await t.until(() => initDone, "启动时初次 /api/app 已完成");
      await page.waitForTimeout(100);
      let appAborts = 0;
      await page.route("**/api/app", route => {
        appAborts++;
        return route.abort();
      });
      // 切换下载源触发一次会失败的 appInfo.refresh()，确认失败后仍保留既有平台与本机状态
      await page.click(`.sd-f[data-line="source"] .k-seg-opt[data-value="${pickSource}"]`);
      await t.until(() => appAborts >= 1, "已触发一次再取 /api/app 并失败");
      await page.evaluate(h => { location.hash = h; }, instUrl(SURV, "settings/jvm"));
      await page.waitForSelector(".st-jv .st-path");
      const tip = (await page.getAttribute(".st-jv .st-path", "data-tip")) || "";
      await page.click('.in-head button[aria-label="更多操作"]');
      await page.waitForSelector("#menus .k-menu-it");
      const menuOpen = await page.locator('#menus .k-menu-it:has-text("打开服务器文件夹")').count();
      const menuDisabled = menuOpen ? await page.locator('#menus .k-menu-it:has-text("打开服务器文件夹")').getAttribute("aria-disabled") : null;
      await page.keyboard.press("Escape");
      return { tip, menuOpen, menuDisabled };
    };

    const lin = await probe({ platform: "linux", headless: true, base: "/var/lib/minedeck", local: true }, "official");
    t.ok(lin.tip.includes("./run.sh") && !lin.tip.includes("run.bat"), "Linux 再取 /api/app 失败后仍说 ./run.sh：" + lin.tip);
    t.eq(lin.menuOpen, 0, "Linux 再取 /api/app 失败后仍不出打开服务器文件夹");

    const win = await probe({ platform: "windows", headless: false, base: "", local: true }, "mirror");
    t.ok(win.tip.includes("run.bat") && !win.tip.includes("./run.sh"), "Windows 再取 /api/app 失败后仍说 run.bat：" + win.tip);
    t.ok(win.menuOpen === 1 && win.menuDisabled !== "true", "Windows 本机仍保留可用的打开服务器文件夹");

    const scriptErrs = t.errors.filter(e => !e.includes("Failed to load resource") && !e.includes("ERR_FAILED"));
    t.eq(scriptErrs, [], "不应产生未捕获脚本错误");
  },

  "定时任务：两个窗口各自增删、改开关与挪文件夹时只按条发差量，另一边加的或挪走的不受影响": async t => {
    // 1) A 加一条，早打开的 B 删一条、加一条、关崩溃重启 -> B 只按条发，A 加的仍在
    const pa = await t.open(instUrl(SURV, "tasks"));
    const pb = await openSecondPage(t, instUrl(SURV, "tasks"));
    await Promise.all([pa.waitForSelector(".tk-row"), pb.waitForSelector(".tk-row")]);
    const putsA = watchReqs(pa, (r, p) => r.method() === "PUT" && p.endsWith("/policies"));
    const putsB = watchReqs(pb, (r, p) => r.method() === "PUT" && p.endsWith("/policies"));

    await pa.click('.tk-add .k-seg[aria-label="任务类型"] .k-seg-opt[data-value="backup"]');
    await pa.fill(".tk-at .tk-in", "05:00");
    await pa.locator(".tk-at .tk-in").blur();
    await pa.click(".tk-addb");
    await pa.click(".tk .k-sbar-save");
    await t.until(() => putsA.length === 1, "A 提交 PUT /policies");
    t.eq(putsA[0].body, { addSchedules: [{ type: "backup", at: "05:00" }] }, "A 只发加的那一条");

    await pb.getByRole("switch", { name: "崩溃自动重启" }).click();
    const row04 = pb.locator('.tk-row:has-text("每天 04:00")');
    await row04.hover();
    await row04.locator(".tk-more").click({ force: true });
    await pb.click('#menus .k-menu-it:has-text("删除")');
    await pb.click('.tk-add .k-seg[aria-label="任务类型"] .k-seg-opt[data-value="command"]');
    await pb.fill(".tk-at .tk-in", "21:30");
    await pb.locator(".tk-at .tk-in").blur();
    await pb.fill(".tk-cmd .tk-in", "say 晚安");
    await pb.click(".tk-addb");
    await pb.click(".tk .k-sbar-save");
    await pb.click('#dialogs .k-dlg .k-btn-dgr:has-text("确认保存")'); // 里面有定时命令，要再确认一次
    await t.until(() => putsB.length === 1, "B 提交 PUT /policies");
    t.ok(!("schedules" in putsB[0].body), "B 不发整张 schedules 表");
    t.eq(putsB[0].body, {
      crashRestart: false,
      removeSchedules: [{ type: "restart", at: "04:00" }],
      addSchedules: [{ type: "command", at: "21:30", args: "say 晚安" }],
    }, "B 只按条发增删和改动开关");

    await waitForSaves(putsA[0], putsB[0]);
    let pol = await apiJson(t, `/api/instances/${encodeURIComponent(SURV)}/policies`);
    t.eq(pol.crashRestart, false, "崩溃重启已保存为关");
    t.eq(pol.schedules.map(s => `${s.type} ${s.at}`).sort(), ["backup 05:00", "command 20:00", "command 21:30"], "A 加的 05:00 仍在，B 的增删也生效");
    await pb.reload();
    await pb.waitForSelector(".tk-row");
    t.eq(await pb.locator(".tk-row").count(), 3, "B 刷新后看得到全部 3 条");

    // 2) 一边把每小时存档挪进新文件夹，另一边删掉它并加上每小时扫地：挪过去的还在，扫地也加上
    await apiJson(t, `/api/instances/${encodeURIComponent(SURV)}/policies`, {
      method: "PUT",
      body: JSON.stringify({ addSchedules: [{ type: "backup", every: 60, group: "存档" }] }),
    });
    const pa2 = await t.open(instUrl(SURV, "tasks"));
    const pb2 = await openSecondPage(t, instUrl(SURV, "tasks"));
    await Promise.all([pa2.waitForSelector('.tk-fd[data-folder="存档"]'), pb2.waitForSelector('.tk-fd[data-folder="存档"]')]);
    const putsA2 = watchReqs(pa2, (r, p) => r.method() === "PUT" && p.endsWith("/policies"));
    const putsB2 = watchReqs(pb2, (r, p) => r.method() === "PUT" && p.endsWith("/policies"));

    const rowA = pa2.locator('.tk-row:has-text("每隔 1 小时")');
    await rowA.hover();
    await rowA.locator(".tk-more").click({ force: true });
    await pa2.click('#menus [data-new-folder="1"]');
    await pa2.fill("#menus .tk-nf-in", "备份");
    await pa2.press("#menus .tk-nf-in", "Enter");
    await pa2.click(".tk .k-sbar-save");
    await t.until(() => putsA2.length === 1, "A 挪文件夹保存");
    t.eq(putsA2[0].body, {
      removeSchedules: [{ type: "backup", every: 60, group: "存档" }],
      addSchedules: [{ type: "backup", every: 60, group: "备份" }],
    }, "A 发删原文件夹、加新文件夹");

    const rowB = pb2.locator('.tk-row:has-text("每隔 1 小时")');
    await rowB.hover();
    await rowB.locator(".tk-more").click({ force: true });
    await pb2.click('#menus .k-menu-it:has-text("删除")');
    await pb2.click('.tk-chip[data-pre="sweep"]');
    await pb2.click(".tk .k-sbar-save");
    await pb2.click('#dialogs .k-dlg .k-btn-dgr:has-text("确认保存")'); // 里面有定时命令，要再确认一次
    await t.until(() => putsB2.length === 1, "B 删除并加扫地保存");
    t.eq(putsB2[0].body, {
      removeSchedules: [{ type: "backup", every: 60, group: "存档" }],
      addSchedules: [{ type: "command", every: 60, args: "kill @e[type=item]", group: "扫地" }],
    }, "B 按条删原处并加每小时扫地");

    await waitForSaves(putsA2[0], putsB2[0]);
    pol = await apiJson(t, `/api/instances/${encodeURIComponent(SURV)}/policies`);
    const got = pol.schedules.filter(s => s.every).map(s => `${s.type} ${s.every} ${s.group || ""}`).sort();
    t.eq(got, ["backup 60 备份", "command 60 扫地"], "A 挪进「备份」的那条还在，B 加的扫地也在");
  },

  "定时任务：空文件夹名拦截、尖括号原样显示，非法时间/间隔与重复任务拦截、换类型不带命令、挪文件夹算一项且空文件夹消失": async t => {
    const page = await t.open(instUrl(SURV, "tasks"));
    await page.waitForSelector(".tk-row");
    const puts = watchReqs(page, (r, p) => r.method() === "PUT" && p.endsWith("/policies"));

    // 1) 非法时间 25:00 标红拦下；2130 补齐成 21:30
    const beforeRows = await page.locator(".tk-row").count();
    await page.fill(".tk-at .tk-in", "25:00");
    await page.click(".tk-addb", { force: true });
    t.ok(await page.locator(".tk-at").evaluate(el => el.classList.contains("is-bad")), "25:00 标红拦下");
    t.eq(await page.locator(".tk-row").count(), beforeRows, "非法时间不加入列表");

    await page.fill(".tk-at .tk-in", "2130");
    await page.locator(".tk-at .tk-in").blur();
    t.eq(await page.inputValue(".tk-at .tk-in"), "21:30", "2130 失焦补齐成 21:30");

    // 2) 命令与文件夹名含 < & " 原样显示，空文件夹名标红不关菜单
    await page.click('.tk-add .k-seg[aria-label="任务类型"] .k-seg-opt[data-value="command"]');
    await page.fill(".tk-cmd .tk-in", `say <b>&"hi"`);
    await page.click(".tk-addb");
    const cmdRow = page.locator(".tk-row").filter({ hasText: `say <b>&"hi"` });
    await cmdRow.waitFor();
    await cmdRow.hover();
    await cmdRow.locator(".tk-more").click({ force: true });
    await page.click('#menus [data-new-folder="1"]');
    await page.press("#menus .tk-nf-in", "Enter");
    t.ok(await page.locator("#menus .tk-nf").evaluate(el => el.classList.contains("is-bad")), "空文件夹名标红且不关菜单");
    const evil = `<img src=x onerror=__xss=1>&"夹`;
    await page.fill("#menus .tk-nf-in", evil);
    await page.press("#menus .tk-nf-in", "Enter");
    await t.until(async () => (await page.locator("#menus .tk-nf").count()) === 0, "合法名称回车关闭菜单");

    const xssCheck = await page.evaluate(() => ({
      imgs: document.querySelectorAll(".tk-list img, .tk-list b").length,
      fn: document.querySelector(".tk-fd .tk-fn")?.textContent || "",
      what: [...document.querySelectorAll(".tk-row .tk-what")].map(e => e.textContent),
      xss: window.__xss,
    }));
    t.eq(xssCheck.imgs, 0, "列表里不冒出 <img> 或 <b> 元素");
    t.eq(xssCheck.fn, evil, "文件夹名原样显示");
    t.ok(xssCheck.what.includes(`say <b>&"hi"`), "命令里的 HTML 原样显示");
    t.eq(xssCheck.xss, undefined, "不执行文件夹名里的脚本");

    // 打开另一行菜单，确认菜单里文件夹名同样原样显示且无 <img>
    const r04 = page.locator('.tk-row:has-text("每天 04:00")');
    await r04.hover();
    await r04.locator(".tk-more").click({ force: true });
    const menuCheck = await page.evaluate(() => ({
      labels: [...document.querySelectorAll("#menus .k-menu-lbl")].map(e => e.textContent),
      imgs: document.querySelectorAll("#menus img").length,
    }));
    t.ok(menuCheck.labels.includes(evil) && menuCheck.imgs === 0, "菜单里原样显示文件夹名且无 img");
    await page.keyboard.press("Escape");
    await page.click(".tk .k-sbar-discard");

    // 3) 命令框切回备份后禁用且不带残留命令；每隔备份下限 30 分、上限 12 小时；跨文件夹重复添加被拦截
    await page.click('.tk-add .k-seg[aria-label="任务类型"] .k-seg-opt[data-value="command"]');
    await page.fill(".tk-cmd .tk-in", "say 不该带上");
    await page.click('.tk-add .k-seg[aria-label="任务类型"] .k-seg-opt[data-value="backup"]');
    t.eq(await page.locator(".tk-cmd .tk-in").isDisabled(), true, "切为备份后命令框禁用");
    await page.click('.tk-add .k-seg[aria-label="执行方式"] .k-seg-opt[data-value="every"]');
    await page.waitForSelector(".tk-whenv .k-step-val");
    // 尝试输入 10 分钟（低于备份最短 30 分钟）和 13 小时（超过最长 12 小时），均被步进拒绝不改值
    const initStep = await page.textContent(".tk-whenv .k-step-val");
    await page.click(".tk-whenv .k-step-val");
    await page.fill(".tk-whenv .k-step-in", "10 分钟");
    await page.press(".tk-whenv .k-step-in", "Enter");
    await page.press(".tk-whenv .k-step-in", "Escape");
    t.eq(await page.textContent(".tk-whenv .k-step-val"), initStep, "低于 30 分钟被拦截保持原值");
    await page.click(".tk-whenv .k-step-val");
    await page.fill(".tk-whenv .k-step-in", "13 小时");
    await page.press(".tk-whenv .k-step-in", "Enter");
    await page.press(".tk-whenv .k-step-in", "Escape");
    t.eq(await page.textContent(".tk-whenv .k-step-val"), initStep, "超过 12 小时被拦截保持原值");

    // 放到「存档」文件夹并添加
    await page.click(".tk-sel");
    await page.click('#menus [data-new-folder="1"]');
    await page.fill("#menus .tk-nf-in", "存档");
    await page.press("#menus .tk-nf-in", "Enter");
    await page.click(".tk-addb");
    await page.waitForSelector('.tk-fd[data-folder="存档"]');

    // 换个文件夹再加同一条每隔 1 小时备份：被拦截，行数不变
    const cntAfterAdd = await page.locator(".tk-row").count();
    await page.click(".tk-sel");
    await page.click('#menus [data-new-folder="1"]');
    await page.fill("#menus .tk-nf-in", "别的");
    await page.press("#menus .tk-nf-in", "Enter");
    await page.click(".tk-addb");
    t.eq(await page.locator(".tk-row").count(), cntAfterAdd, "换文件夹添加相同任务被拦截");
    t.eq(await page.locator('.tk-fd[data-folder="别的"]').count(), 0, "被拦截后不会建空文件夹");

    // 一键添加每小时扫地 -> 保存只发这两条且备份不带残留命令
    await page.click('.tk-chip[data-pre="sweep"]');
    await page.waitForSelector('.tk-fd[data-folder="扫地"]');
    await page.click(".tk .k-sbar-save");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("确认保存")'); // 里面有定时命令，要再确认一次
    await t.until(() => puts.length === 1, "保存新加的两条每隔任务");
    t.eq(puts[0].body, {
      addSchedules: [
        { type: "backup", every: 60, group: "存档" },
        { type: "command", every: 60, args: "kill @e[type=item]", group: "扫地" },
      ],
    }, "备份不带残留命令，每小时扫地带 every=60 和 group=扫地");

    // 刷新后分组保留，再点扫地预设不重复添加
    await page.reload();
    await page.waitForSelector('.tk-fd[data-folder="扫地"]');
    const cntReload = await page.locator(".tk-row").count();
    await page.click('.tk-chip[data-pre="sweep"]');
    t.eq(await page.locator(".tk-row").count(), cntReload, "已保存后重复点每小时扫地不再添加");

    // 4) 把「存档」里唯一一条挪去「备份」：只算 1 项修改，「存档」空文件夹自动消失，保存发删旧加新
    const bkRow = page.locator('.tk-row:has-text("每隔 1 小时"):has-text("备份")');
    await bkRow.hover();
    await bkRow.locator(".tk-more").click({ force: true });
    await page.click('#menus [data-new-folder="1"]');
    await page.fill("#menus .tk-nf-in", "备份");
    await page.press("#menus .tk-nf-in", "Enter");
    await t.until(async () => (await page.locator('.tk-fd[data-folder="存档"]').count()) === 0, "挪空后「存档」文件夹自动消失");
    t.ok((await page.textContent(".tk .k-sbar-count")).includes("1 项修改未保存"), "跨文件夹移动只算 1 项未保存");
    await page.click(".tk .k-sbar-save");
    await t.until(() => puts.length === 2, "保存挪文件夹");
    t.eq(puts[1].body, {
      removeSchedules: [{ type: "backup", every: 60, group: "存档" }],
      addSchedules: [{ type: "backup", every: 60, group: "备份" }],
    }, "挪文件夹只发删原处、加新处");
  },

  "玩家：停服切白名单只写配置不发命令，运行中关闭同步发 whitelist off，MC 26.3 未写该项时默认开": async t => {
    // 开关只发 PUT …/whitelist 这一个请求，写配置和通知服务器由后端完成（同 instance.whitelist.set）
    const wlOf = name => t.mock.state.instances.find(i => i.name === name).whitelistOn;
    await t.state({
      stage4: { active: true },
      inst: { name: PACK, status: "stopped", whitelistOn: false },
      commands: [],
      whitelistPuts: [],
    });
    const pStop = await t.open(instUrl(PACK, "players"));
    await pStop.waitForSelector('[data-pl-col="wl"] .k-sw');
    await pStop.click('[data-pl-col="wl"] .k-sw');
    await t.until(() => (t.mock.state.whitelistPuts || []).length === 1, "停服切白名单发出开关请求");
    t.eq([t.mock.state.whitelistPuts, wlOf(PACK)], [[{ inst: PACK, on: true }], true], "请求开启，配置里写成开");
    t.eq(t.mock.state.commands || [], [], "停着的服务器收不到命令");

    // 运行中关闭白名单：配置写成关，服务器收到 whitelist off
    await t.state({ inst: { name: SURV, status: "running", whitelistOn: true }, commands: [], whitelistPuts: [] });
    const pRun = await t.open(instUrl(SURV, "players"));
    await pRun.waitForSelector('[data-pl-col="wl"] .k-sw');
    await pRun.click('[data-pl-col="wl"] .k-sw');
    await t.until(() => (t.mock.state.commands || []).some(c => c.cmd === "whitelist off"), "运行中关闭白名单，服务器收到 whitelist off");
    t.eq([t.mock.state.whitelistPuts, wlOf(SURV)], [[{ inst: SURV, on: false }], false], "请求关闭，配置里写成关");

    // whitelistOn 为 null 且 MC 26.3：按服务端默认值显示开启
    await t.state({ inst: { name: PACK, whitelistOn: null, mc: "26.3" } });
    const p263 = await t.open(instUrl(PACK, "players"));
    await p263.waitForSelector('[data-pl-col="wl"] .k-sw');
    t.eq(await p263.getAttribute('[data-pl-col="wl"] .k-sw', "aria-checked"), "true", "MC 26.3 未写 white-list 时默认显示开启");
  },

  "备份：运行中还原发 stopFirst 且还原后标当前存档，停服还原不带 stopFirst，交接包同名备份不误标，旧位置备份仅本机可打开": async t => {
    await t.state({ stage4: { active: true }, inst: { name: SURV, status: "running" }, lifecycle: [] });
    const page = await t.open(instUrl(SURV, "world/backups"));
    await page.waitForSelector(".wd-bk .wd-row");
    const restores = watchReqs(page, (r, p) => r.method() === "POST" && p.endsWith("/backups/restore"));

    // 1) 运行中还原「打龙前」-> stopFirst: true，完成后标当前存档且切页回来仍在
    const dragonRow = page.locator('.wd-row:has-text("打龙前")');
    await dragonRow.hover();
    await dragonRow.locator('[data-act="restore"]').click();
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => restores.length === 1, "发出运行中还原请求");
    t.eq(restores[0].body, { file: "20261025-221000.000000000-打龙前.zip", stopFirst: true }, "运行中还原带 stopFirst=true");
    await t.until(async () => (await dragonRow.locator('.wd-tag.is-acc:has-text("当前存档")').count()) === 1, "还原后该行标当前存档");
    await page.waitForSelector('.in-kv-k:has-text("上次启动")');

    await page.click('.in-tab[data-tab="console"]');
    await page.waitForSelector(".in-ctb");
    await page.click('.in-tab[data-tab="world"]');
    await page.waitForSelector('.wd-row:has-text("打龙前") .wd-tag.is-acc:has-text("当前存档")');

    // 2) 此时已停服：再还原另一份备份，确认键不写停服且不带 stopFirst: true
    const firstRow = page.locator(".wd-row").first();
    await firstRow.hover();
    await firstRow.locator('[data-act="restore"]').click();
    await page.waitForSelector("#dialogs .k-mask:not(.is-leave) .k-dlg");
    t.eq((await page.textContent('#dialogs .k-mask:not(.is-leave) [data-key="ok"]')).trim(), "还原存档", "停服确认键为还原存档");
    await page.click('#dialogs .k-mask:not(.is-leave) [data-key="ok"]');
    await t.until(() => restores.length === 2, "发出停服还原请求");
    t.ok(!restores[1].body.stopFirst, "停服还原不带 stopFirst: true");

    // 3) 交接包带来的 worldFrom.carried 与本机同名备份文件共存：列表行绝不误标当前存档
    const FILE = "20261108-234100.000000000-拆主基地前.zip";
    await t.state({
      inst: {
        name: SURV,
        worldFrom: { backup: FILE, label: "拆主基地前", backupTime: "2026-11-08 23:41:00", at: "2026-11-12 20:05:31", carried: true },
        backups: [{ file: FILE, sizeMb: 1, time: "2026-11-08 23:41:00", label: "拆主基地前" }],
      },
    });
    const pCar = await t.open(instUrl(SURV, "world/backups"));
    await pCar.waitForSelector(".wd-bk .wd-row");
    t.eq(await pCar.locator(".wd-row .wd-tag.is-acc").count(), 0, "carried 同名本机备份不误标当前存档");
    t.ok((await pCar.textContent(".wd-now")).includes("随交接包带入"), "页顶提示随交接包带入");

    // 本机还原后该备份已不在列表中 -> 页顶仍写出从该备份还原
    await t.state({
      inst: {
        name: SURV,
        worldFrom: { backup: "gone.zip", label: "已删备份", backupTime: "2026-11-01 10:00", at: "2026-11-15 21:05:00" },
        backups: [{ file: FILE, sizeMb: 1, time: "2026-11-08 23:41:00", label: "拆主基地前" }],
      },
    });
    const pGone = await t.open(instUrl(SURV, "world/backups"));
    await pGone.waitForSelector(".wd-now");
    t.ok((await pGone.textContent(".wd-now")).includes("2026-11-01 10:00"), "备份不在列表时页顶仍说明来源");

    // 4) 改存放位置前的旧备份（elsewhere）：本机点开原文件夹，局域网点击不发 /api/openpath
    const OLD = "E:\\旧备份\\" + SURV;
    await t.state({
      local: true,
      inst: {
        name: SURV,
        backupDir: "F:\\新备份\\" + SURV,
        backups: [
          { file: "new.zip", sizeMb: 1, time: "2026-11-16 03:00:00" },
          { file: "old.zip", sizeMb: 2, time: "2026-10-26 04:00:00", dir: OLD, elsewhere: true },
        ],
      },
    });
    const pLoc = await t.open(instUrl(SURV, "world/backups"));
    await pLoc.waitForSelector('.wd-row[data-bk-file="old.zip"] .wd-tag:has-text("位于原文件夹")');
    await pLoc.click('.wd-row[data-bk-file="old.zip"] .wd-tag:has-text("位于原文件夹")');
    await t.until(() => t.mock.state.lastOpenPath === OLD, "本机点击位于原文件夹调用 /api/openpath 传原路径");

    await t.state({ local: false });
    const pLan = await t.open(instUrl(SURV, "world/backups"));
    await pLan.waitForSelector('.wd-row[data-bk-file="old.zip"] .wd-tag:has-text("位于原文件夹")');
    const opens = watchReqs(pLan, (r, p) => p === "/api/openpath");
    await pLan.click('.wd-row[data-bk-file="old.zip"] .wd-tag:has-text("位于原文件夹")');
    await pLan.waitForTimeout(250);
    t.eq(opens.length, 0, "局域网点击位于原文件夹不发 /api/openpath");
  },

  "地图导入：地图比服务器新或磁盘空间不足时标红阻断，强制点击不弹确认也不发导入请求": async t => {
    await t.state({ world: { reset: true } });
    const page = await t.open(instUrl(PACK, "world/map"));
    await page.waitForSelector(".wd-home");
    const imports = watchReqs(page, (r, p) => r.method() === "POST" && p === "/api/world/import");

    await page.fill(".wd-prow input", "D:\\Maps\\newer-map");
    await page.click('.wd-prow button[aria-label="检测地图路径"]');
    await page.waitForSelector(".wd-cand");
    await page.click('.wd-foot .k-btn-pri:has-text("下一步")');
    await page.waitForSelector(".wd-rel");
    t.ok((await page.locator(".wd-rel .wd-tag.is-bad").textContent()).includes("无法读取"), "新版地图核对页标红");
    t.ok((await page.textContent(".wd-issues")).includes("26.2"), "阻断说明写出地图版本 26.2");
    const goBtn = page.locator('.wd-foot .k-btn-pri:has-text("开始导入")');
    t.eq(await goBtn.getAttribute("aria-disabled"), "true", "新版地图导入键置灰");
    await goBtn.click({ force: true });
    await page.waitForTimeout(250);
    t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "新版地图被拦下不弹确认框");
    t.eq(imports.length, 0, "新版地图被拦下不发 /api/world/import");

    // 磁盘空间不够同样拦下
    await t.state({ world: { free: 100 * 1024 * 1024 } });
    await page.click('.wd-foot button:has-text("上一步")');
    await page.waitForSelector(".wd-cand");
    await page.click('.wd-foot button:has-text("上一步")');
    await page.waitForSelector(".wd-home");
    await page.fill(".wd-prow input", "D:\\Maps\\plain-world");
    await page.click('.wd-prow button[aria-label="检测地图路径"]');
    await page.waitForSelector(".wd-cand");
    await page.click('.wd-foot .k-btn-pri:has-text("下一步")');
    await page.waitForSelector(".wd-rel");
    t.ok((await page.textContent(".wd-issues")).includes("磁盘空间不够"), "核对页写出磁盘空间不够");
    t.eq(await goBtn.getAttribute("aria-disabled"), "true", "空间不足导入键置灰");
    await goBtn.click({ force: true });
    await page.waitForTimeout(250);
    t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "空间不足不弹确认框");
    t.eq(imports.length, 0, "空间不足不发 /api/world/import");
  },

  "地图导入：多地图压缩包选候选且损坏项禁选、换选不清扫描；基岩版与相对路径拒收；局域网限上传且带进度": async t => {
    t.allowErrors = true; // 相对路径主动触发后端 400，末尾校验无未捕获脚本错
    await t.state({ world: { reset: true } });
    const page = await t.open(instUrl(PACK, "world/map"));
    await page.waitForSelector(".wd-home");
    const plans = watchReqs(page, (r, p) => r.method() === "POST" && p === "/api/world/plan");

    // 1) 多地图压缩包
    await page.fill(".wd-prow input", "D:\\Maps\\multi-pack.zip");
    await page.click('.wd-prow button[aria-label="检测地图路径"]');
    await page.waitForSelector(".wd-cand");
    t.eq(await page.locator(".wd-cand").count(), 3, "列出 3 张候选地图");
    t.eq(plans.length, 0, "选地图前还没发 /api/world/plan");
    const c3 = page.locator('.wd-cand[data-cand-id="c3"]');
    t.ok(await c3.evaluate(el => el.classList.contains("is-off")), "损坏候选标为不可选");
    await c3.click();
    t.ok(!(await c3.evaluate(el => el.classList.contains("is-on"))), "点击损坏候选不会选中");

    await page.click('.wd-cand[data-cand-id="c2"]');
    await page.click('.wd-foot .k-btn-pri:has-text("下一步")');
    await page.waitForSelector(".wd-rel");
    t.eq(t.mock.state.world.lastPlan.candidate, "c2", "按所选 c2 生成计划");
    await page.click('.wd-foot button:has-text("上一步")');
    await page.waitForSelector(".wd-cand");
    await page.click('.wd-cand[data-cand-id="c1"]');
    await page.click('.wd-foot .k-btn-pri:has-text("下一步")');
    await page.waitForSelector(".wd-rel");
    t.eq(t.mock.state.world.lastPlan.candidate, "c1", "回去换选 c1 生成计划");
    t.eq(t.mock.state.world.discards, [], "换选候选期间不清掉扫描结果");

    // 退回首页清掉多地图扫描
    await page.click('.wd-foot button:has-text("上一步")');
    await page.waitForSelector(".wd-cand");
    await page.click('.wd-foot button:has-text("上一步")');
    await page.waitForSelector(".wd-home");

    // 2) 基岩版路径与相对路径、上传 .mcworld 均就地拒收
    const plansBefore = plans.length;
    await page.fill(".wd-prow input", "D:\\Maps\\bedrock-world");
    await page.click('.wd-prow button[aria-label="检测地图路径"]');
    await page.waitForSelector(".wd-dz.is-bad");
    const badTxt = await page.textContent(".wd-dz-s.is-bad");
    t.ok(badTxt.includes("基岩版") && badTxt.includes("改扩展名转不过来"), "基岩版原因摆在最前：" + badTxt);
    t.eq(plans.length, plansBefore, "基岩版不发 /api/world/plan");
    await t.until(() => t.mock.state.world.discards.includes(t.mock.state.world.lastScan.id), "基岩版拒收后自动清理暂存扫描");

    await page.fill(".wd-prow input", "Maps\\SkyCity");
    await page.click('.wd-prow button[aria-label="检测地图路径"]');
    await t.until(async () => (await page.textContent(".wd-dz-s.is-bad")).includes("完整"), "相对路径说明需要完整路径");

    await page.setInputFiles('.wd-dz input[type="file"]', fakeZip("MyWorld.mcworld"));
    await t.until(async () => (await page.textContent(".wd-dz-s.is-bad")).includes("基岩版"), "上传 .mcworld 显示基岩版拒绝原因");

    // 3) 局域网禁用本机路径与挑文件夹，只能上传 ZIP 并显示进度
    await t.state({ local: false, world: { reset: true } });
    const pLan = await t.open(instUrl(PACK, "world/map"));
    await pLan.waitForSelector(".wd-home");
    t.ok(await pLan.locator(".wd-prow").evaluate(el => el.classList.contains("is-off")), "局域网路径栏置灰");
    t.eq(await pLan.getAttribute(".wd-prow input", "readonly"), "", "局域网路径输入框只读");
    t.eq(await pLan.getAttribute('.wd-prow button[aria-label="检测地图路径"]', "aria-disabled"), "true", "局域网禁用路径检测键");
    await pLan.evaluate(() => {
      window.__upSeen = [];
      new MutationObserver(() => {
        const el = document.querySelector(".wd-uptxt");
        if (el) window.__upSeen.push(el.textContent);
      }).observe(document.body, { subtree: true, childList: true, characterData: true });
    });
    await pLan.setInputFiles('.wd-dz input[type="file"]', fakeZip("SkyCity.zip"));
    await pLan.waitForSelector(".wd-cand");
    const upSeen = await pLan.evaluate(() => window.__upSeen);
    t.ok(t.mock.state.world.lastScan.uploaded === true && t.mock.state.world.lastScan.name === "SkyCity.zip", "局域网上传 ZIP 成功");
    t.ok(upSeen.some(s => s.includes("%")), "上传过程显示百分比进度：" + JSON.stringify(upSeen));
    t.eq(t.errors.filter(e => !e.includes("Failed to load resource")), [], "不应有未捕获脚本错");
  },

  "地图导入：地图名、说明书和恢复点里的 HTML 与网址只当纯文本显示，不产生标签也不执行脚本": async t => {
    await t.state({ world: { reset: true } });
    const page = await t.open(instUrl(PACK, "world/map"));
    await page.waitForSelector(".wd-home");

    await page.fill(".wd-prow input", "D:\\Maps\\xss-skycity");
    await page.click('.wd-prow button[aria-label="检测地图路径"]');
    await page.waitForSelector(".wd-cand");

    const candInfo = await page.evaluate(() => ({
      name: document.querySelector(".wd-cm-n")?.textContent || "",
      kids: document.querySelector(".wd-cm-n")?.children.length ?? -1,
      imgs: document.querySelectorAll(".wd-map img").length,
      xss: window.__wixss,
    }));
    t.ok(candInfo.name.includes("<img src=x onerror=") && candInfo.kids === 0 && candInfo.imgs === 0 && candInfo.xss === undefined, "地图名只当纯文本：" + JSON.stringify(candInfo));

    await page.click('button[aria-label="查看说明书"]');
    await page.waitForSelector("#dialogs .k-raw-text");
    const rd = await page.evaluate(() => {
      const pre = document.querySelector("#dialogs .k-raw-text");
      return {
        text: pre?.textContent || "",
        kids: pre?.children.length ?? -1,
        links: document.querySelectorAll("#dialogs a, #dialogs img, #dialogs b").length,
        xss: window.__wixss,
      };
    });
    t.ok(rd.text.includes('<img src=x onerror="window.__wixss=1">') && rd.text.includes("<b>不该变粗</b>") && rd.text.includes("https://example.com/skycity"), "说明书保留原文");
    t.eq(rd.kids, 0, "说明书内部无 HTML 子节点");
    t.eq(rd.links, 0, "说明书里网址不变成链接且不生成 img/b 标签");
    t.eq(rd.xss, undefined, "打开说明书未执行脚本");
    await page.click('#dialogs [data-key="close"]');

    await page.click('.wd-foot .k-btn-pri:has-text("下一步")');
    await page.waitForSelector(".wd-rel");
    await page.locator('.wd-strip .k-sw').click();
    await page.click('.wd-foot .k-btn-pri:has-text("开始导入")');
    await page.waitForSelector("#dialogs .k-dlg");
    const md1 = await page.evaluate(() => ({ imgs: document.querySelectorAll("#dialogs img, .wd-map img").length, xss: window.__wixss }));
    t.eq(md1, { imgs: 0, xss: undefined }, "导入确认框无注入标签");
    await page.click('#dialogs [data-key="cancel"]');

    // 恢复点列表与换回确认框中的来源名/地图名同样纯文本渲染
    await t.state({
      world: {
        inst: {
          [PACK]: {
            points: [{
              id: "wxss00001", state: "committed", created: "2026-11-12T20:10:00+08:00",
              source: '<img src=x onerror="window.__wixss=2">.zip',
              candidate: '<b>加粗</b><img src=x onerror="window.__wixss=3">',
              levelName: "world", hasOld: true, oldBytes: 1e8, keptBytes: 0, canReturn: true, error: "<i>x</i>",
            }],
          },
        },
      },
    });
    const p2 = await t.open(instUrl(PACK, "world/map"));
    await p2.waitForSelector('.wd-pt[data-pt-id="wxss00001"]');
    const pt = await p2.evaluate(() => ({
      text: document.querySelector('.wd-pt[data-pt-id="wxss00001"]')?.textContent || "",
      bad: document.querySelectorAll(".wd-pt img, .wd-pt b, .wd-pt i").length,
      xss: window.__wixss,
    }));
    t.ok(pt.text.includes("<b>加粗</b>") && pt.bad === 0 && pt.xss === undefined, "恢复点纯文本显示：" + JSON.stringify(pt));
    await p2.click('.wd-pt[data-pt-id="wxss00001"] button:has-text("换回")');
    await p2.waitForSelector("#dialogs .k-dlg");
    const md2 = await p2.evaluate(() => ({
      body: document.querySelector("#dialogs .k-dlg-body")?.textContent || "",
      bad: document.querySelectorAll("#dialogs img, #dialogs b").length,
      xss: window.__wixss,
    }));
    t.ok(md2.body.includes("<b>加粗</b>") && md2.bad === 0 && md2.xss === undefined, "换回确认框纯文本显示：" + JSON.stringify(md2));
  },

  "地图恢复点：换回和删除过默认聚焦取消的危险确认框、多条只让最近一条换回、运行中禁用、卡住重试恢复成功后解锁": async t => {
    t.allowErrors = true; // 重试恢复失败场景主动触发后端 400，末尾校验无未捕获脚本错
    const pts = [
      { id: "wc3000003", state: "committed", created: "2026-11-12T20:00:00+08:00", source: "C.zip", candidate: "第三张", levelName: "world", hasOld: true, oldBytes: 3e8, keptBytes: 0 },
      { id: "wc2000002", state: "committed", created: "2026-11-11T20:00:00+08:00", source: "B.zip", candidate: "第二张", levelName: "world", hasOld: true, oldBytes: 2e8, keptBytes: 0 },
      { id: "wc1000001", state: "committed", created: "2026-11-10T20:00:00+08:00", source: "A.zip", candidate: "开服时的地图", levelName: "world", hasOld: false, oldBytes: 0, keptBytes: 0 },
    ];
    await t.state({ world: { reset: true, quick: true, inst: { [PACK]: { points: pts } } } });
    const page = await t.open(instUrl(PACK, "world/map"));
    await page.waitForSelector('.wd-pt[data-pt-id="wc3000003"]');
    const restores = watchReqs(page, (r, p) => r.method() === "POST" && p.endsWith("/world/restore"));
    const deletes = watchReqs(page, (r, p) => r.method() === "POST" && p.endsWith("/world/delete"));

    // 多条导入：只有最新 wc3 有换回键，wc2 / wc1 无换回键但均可删除
    t.eq(await page.locator('.wd-pt button:has-text("换回")').count(), 1, "只有最近一次有换回按钮");
    t.eq(await page.locator('.wd-pt[data-pt-id="wc3000003"] button:has-text("换回")').count(), 1, "最新一条 wc3 可换回");
    t.eq(await page.locator('.wd-pt[data-pt-id="wc2000002"] button:has-text("换回")').count(), 0, "更早的 wc2 不可直接换回");
    t.eq(await page.locator('.wd-pt[data-pt-id="wc1000001"] button:has-text("换回")').count(), 0, "导入前无世界的 wc1 无换回键");

    // 换回危险确认框默认聚焦取消，按回车不发请求
    await page.click('.wd-pt[data-pt-id="wc3000003"] button:has-text("换回")');
    await page.waitForSelector("#dialogs .k-dlg");
    t.eq(await page.evaluate(() => document.activeElement?.textContent.trim()), "取消", "换回确认框默认聚焦取消");
    t.eq(await page.locator('#dialogs [data-key="ok"].k-btn-dgr').count(), 1, "换回确认键为危险红键");
    await page.keyboard.press("Enter");
    await t.until(async () => (await page.locator("#dialogs .k-mask:not(.is-leave)").count()) === 0, "回车取消换回框");
    t.eq(restores.length, 0, "默认焦点按回车不发换回请求");

    // 确认换回 wc3 -> 发 confirm:"restore"，完成后轮到 wc2 可换回
    await page.click('.wd-pt[data-pt-id="wc3000003"] button:has-text("换回")');
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => restores.length === 1, "发出换回请求");
    t.eq(restores[0].body, { id: "wc3000003", confirm: "restore" }, "换回请求携带 id 与 confirm:restore");
    await t.until(async () => (await page.locator('.wd-foot [data-wd-act="done"]:not([hidden])').count()) === 1, "换回任务完成", 6000);
    await page.click('.wd-foot [data-wd-act="done"]');
    await page.waitForSelector('.wd-pt[data-pt-id="wc2000002"] button:has-text("换回")');
    t.ok((await page.textContent('.wd-pt[data-pt-id="wc3000003"] .wd-tag')).includes("已换回"), "wc3 变为已换回");
    t.eq(await page.locator('.wd-pt[data-pt-id="wc3000003"] button:has-text("换回")').count(), 0, "wc3 不再有换回键");

    // 删除恢复点：危险确认框默认聚焦取消，取消不删，确认带 confirm:"delete"
    await page.click('.wd-pt[data-pt-id="wc1000001"] button[aria-label="删除恢复点"]');
    await page.waitForSelector("#dialogs .k-dlg");
    t.eq(await page.evaluate(() => document.activeElement?.textContent.trim()), "取消", "删除确认框默认聚焦取消");
    await page.click('#dialogs [data-key="cancel"]');
    await t.until(async () => (await page.locator("#dialogs .k-mask:not(.is-leave)").count()) === 0, "取消删除");
    t.eq(deletes.length, 0, "取消不发删除请求");
    await page.click('.wd-pt[data-pt-id="wc1000001"] button[aria-label="删除恢复点"]');
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => deletes.length === 1, "发出删除请求");
    t.eq(deletes[0].body, { id: "wc1000001", confirm: "delete" }, "删除请求携带 id 与 confirm:delete");
    await t.until(async () => (await page.locator('.wd-pt[data-pt-id="wc1000001"]').count()) === 0, "删除后列表移除 wc1");

    // 服务器运行中：换回与删除键都置灰并说明先停服
    await t.state({ inst: { name: PACK, status: "running" } });
    await t.until(async () => (await page.getAttribute('.wd-pt[data-pt-id="wc2000002"] button:has-text("换回")', "aria-disabled")) === "true", "运行中换回键置灰", 6000);
    t.eq(await page.getAttribute('.wd-pt[data-pt-id="wc2000002"] button[aria-label="删除恢复点"]', "aria-disabled"), "true", "运行中删除键置灰");
    t.ok(((await page.getAttribute('.wd-pt[data-pt-id="wc2000002"] button:has-text("换回")', "data-tip")) || "").includes("先停止服务器"), "运行中提示先停止服务器");

    // 卡住时（WI_STUCK）：禁用删除与导入，重试失败保留阻断，重试成功后解除阻断并变未生效
    await t.state({ inst: { name: PACK, status: "stopped" }, world: { reset: true, inst: { [PACK]: { ...WI_STUCK, retryFail: true } } } });
    const pStuck = await t.open(instUrl(PACK, "world/map"));
    await pStuck.waitForSelector('.wd-dz.is-hold button:has-text("重试恢复")');
    t.eq(await pStuck.locator('.wd-pt[data-pt-id="w9aa10001"] button[aria-label="删除恢复点"]').count(), 0, "卡住的记录没有删除键");
    await pStuck.click('.wd-dz.is-hold button:has-text("重试恢复")');
    await t.until(async () => (await pStuck.textContent("#toasts")).includes("重试恢复失败"), "重试失败弹出错误提示");
    t.eq(await pStuck.locator('.wd-dz.is-hold button:has-text("重试恢复")').count(), 1, "重试失败仍停在阻断态");

    await t.state({ world: { inst: { [PACK]: { retryFail: false } } } });
    await pStuck.click('.wd-dz.is-hold button:has-text("重试恢复"):not([aria-busy])'); // 上一次的图标还在转时点了不算
    await t.until(async () => (await pStuck.locator(".wd-dz.is-hold").count()) === 0, "重试恢复成功后解除阻断");
    t.ok((await pStuck.textContent('.wd-pt[data-pt-id="w9aa10001"] .wd-tag')).includes("未生效"), "恢复后状态变为未生效");

    // 读不出来的记录：无换回和删除键，且重试恢复持续失败
    await t.state({
      world: {
        reset: true,
        inst: {
          [PACK]: {
            busy: "换地图的记录读不出来，已暂停启动",
            points: [
              pts[0],
              { id: "w0bad0001", state: "unreadable", created: "0001-01-01T00:00:00Z", source: "", candidate: "", levelName: "", hasOld: false, oldBytes: 5e8, keptBytes: 0, error: "unexpected end of JSON input", stuck: ["D:\\MineDeck\\servers\\create-pack\\.minedeck\\world-import\\w0bad0001"] },
            ],
          },
        },
      },
    });
    const pBad = await t.open(instUrl(PACK, "world/map"));
    await pBad.waitForSelector('.wd-pt[data-pt-id="w0bad0001"]');
    t.eq(await pBad.locator('.wd-pt[data-pt-id="w0bad0001"] button').count(), 0, "读不出来的记录没有换回和删除键");
    t.eq(await pBad.getAttribute('.wd-pt[data-pt-id="wc3000003"] button:has-text("换回")', "aria-disabled"), "true", "有不可读记录时正常恢复点也禁止换回");
    await pBad.click('.wd-dz.is-hold button:has-text("重试恢复")');
    await t.until(async () => (await pBad.textContent("#toasts")).includes("重试恢复失败"), "记录仍读不出来时重试恢复报错");
    t.eq(await pBad.locator(".wd-dz.is-hold").count(), 1, "阻断仍保留");
    t.eq(t.errors.filter(e => !e.includes("Failed to load resource")), [], "不应有未捕获脚本错");
  },

  "地图导入：代理端无世界标签且直达重定向；选文件夹核对双开关与设置提交、取消后重新核对复用扫描、他人完成不回跳且换回任务禁取消": async t => {
    // 1) 代理端无世界与备份标签，直接访问 world/map 自动跳回控制台
    const pProxy = await t.open(instUrl(PROXY, "world/map"));
    await pProxy.waitForSelector(".in-ctb");
    t.eq(await pProxy.locator('.in-tab[data-tab="world"]').count(), 0, "代理端左侧导航无世界与备份标签");
    t.ok(decodeURIComponent(await pProxy.evaluate(() => location.hash)).endsWith("/console"), "代理端访问 world/map 自动落到控制台");

    // 2) 本机挑文件夹 -> 核对双开关拦下 -> 勾选设置 -> 取消确认框不发 -> 确认发出完整请求 -> 切页再回续看任务
    await t.state({ stage4: { active: true }, world: { reset: true, quick: false }, pickDir: "D:\\Maps\\SkyCity" });
    const page = await t.open(instUrl(SURV, "world/map"));
    await page.waitForSelector(".wd-home");
    const imports = watchReqs(page, (r, p) => r.method() === "POST" && p === "/api/world/import");
    const plans = watchReqs(page, (r, p) => r.method() === "POST" && p === "/api/world/plan");

    await page.click('.wd-prow button[aria-label="选择本机地图文件夹"]');
    await page.waitForSelector(".wd-cand");
    await page.click('.wd-foot .k-btn-pri:has-text("下一步")');
    await page.waitForSelector(".wd-rel");
    const scanId = t.mock.state.world.lastScan.id;
    const planId = t.mock.state.world.lastPlan.id;

    // 设置建议默认不勾
    const setSwitches = page.locator(".wd-sets .k-sw");
    t.eq(await setSwitches.count(), 2, "核对页显示两项可调设置");
    t.eq(await setSwitches.nth(0).getAttribute("aria-checked"), "false", "难度建议默认不勾");
    t.eq(await setSwitches.nth(1).getAttribute("aria-checked"), "false", "游戏模式建议默认不勾");

    // 两个必选开关未全勾时点停服并导入：拦下、不弹确认框、不发请求
    await page.click('.wd-foot .k-btn-pri:has-text("停服并导入")');
    t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "双开关都没勾不弹确认框");
    await page.locator(".wd-strip .k-sw").nth(0).click();
    await page.click('.wd-foot .k-btn-pri:has-text("停服并导入")');
    t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "只勾一个开关仍不弹确认框");
    await page.locator(".wd-strip .k-sw").nth(1).click();
    await setSwitches.nth(1).click(); // 勾选 gamemode

    // 取消确认框不发导入请求
    await page.click('.wd-foot .k-btn-pri:has-text("停服并导入")');
    await page.waitForSelector("#dialogs .k-dlg");
    t.eq(await page.evaluate(() => document.activeElement?.textContent.trim()), "取消", "导入确认框默认聚焦取消");
    await page.click('#dialogs [data-key="cancel"]');
    await t.until(async () => (await page.locator("#dialogs .k-mask:not(.is-leave)").count()) === 0, "关闭导入确认框");
    t.eq(imports.length, 0, "取消确认框不发 /api/world/import");

    // 确认后发出精确请求体，且结束前不提前 discard
    await page.click('.wd-foot .k-btn-pri:has-text("停服并导入")');
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="ok"]');
    await page.waitForSelector(".wd-task");
    t.eq(imports.length, 1, "发出导入请求");
    t.eq(imports[0].body, { planId, confirm: "replace", acknowledge: true, stopFirst: true, settings: ["gamemode"] }, "导入请求体完整精确");
    t.eq(t.mock.state.world.discards, [], "任务进行中不提前清检测结果");

    // 切到控制台再切回换地图，续看同一任务
    await page.click('.in-tab[data-tab="console"]');
    await page.waitForSelector(".in-ctb");
    await page.click('.in-tab[data-tab="world"]');
    await page.click('.in-sub[data-sub="map"]');
    await page.waitForSelector(".wd-task");

    // 3) 取消导入后点「重新核对地图」带着同一个 scanId 重新调 /api/world/plan
    await t.state({ world: { reset: true, quick: false } });
    const pAgain = await t.open(instUrl(PACK, "world/map"));
    await pAgain.waitForSelector(".wd-home");
    const plans2 = watchReqs(pAgain, (r, p) => r.method() === "POST" && p === "/api/world/plan");
    await pAgain.fill(".wd-prow input", "D:\\Maps\\plain");
    await pAgain.click('.wd-prow button[aria-label="检测地图路径"]');
    await pAgain.waitForSelector(".wd-cand");
    const sid2 = t.mock.state.world.lastScan.id;
    await pAgain.click('.wd-foot .k-btn-pri:has-text("下一步")');
    await pAgain.waitForSelector(".wd-rel");
    await pAgain.click('.wd-foot .k-btn-pri:has-text("开始导入")');
    await pAgain.waitForSelector("#dialogs .k-dlg");
    await pAgain.click('#dialogs [data-key="ok"]');
    await pAgain.waitForSelector('.wd-foot [data-wd-act="cancel"]');
    await pAgain.click('.wd-foot [data-wd-act="cancel"]');
    await pAgain.waitForSelector("#dialogs .k-dlg");
    await pAgain.click('#dialogs [data-key="ok"]');
    await pAgain.waitForSelector('.wd-foot [data-wd-act="again"]:not([hidden])');
    const hold = t.hold();
    await pAgain.route("**/api/world/plan", async r => { await hold.wait; await r.continue(); });
    await pAgain.click('.wd-foot [data-wd-act="again"]');
    t.ok(await t.turned(pAgain, '.wd-foot [data-wd-act="again"] .ico') > 10, "核对着的时候键上转着");
    await pAgain.click('.wd-foot [data-wd-act="again"]');
    hold.open();
    await pAgain.waitForSelector(".wd-rel");
    t.eq(plans2.length, 2, "重新核对地图再次调用 /api/world/plan");
    t.eq(plans2[1].body.scanId, sid2, "重新核对复用同一个 scanId");

    // 4) 他人发起的换地图完成后点「完成」不回跳；他人换回任务取消键置灰不发 /api/world/cancel
    await t.state({ world: { reset: true, quick: true, foreignTask: { inst: PACK, kind: "import" } } });
    const pFor = await t.open(instUrl(PACK, "world/map"));
    await t.until(async () => (await pFor.locator('.wd-foot [data-wd-act="done"]:not([hidden])').count()) === 1, "他人导入任务结束", 6000);
    await pFor.click('.wd-foot [data-wd-act="done"]');
    await pFor.waitForSelector(".wd-home");
    await pFor.waitForTimeout(800);
    t.eq(await pFor.locator(".wd-home").count(), 1, "点完成后停在首页不被拉回任务页");

    await t.state({ world: { reset: true, quick: false, foreignTask: { inst: PACK, kind: "restore", point: "w7f3a9c21" } } });
    const pRest = await t.open(instUrl(PACK, "world/map"));
    await pRest.waitForSelector('.wd-foot [data-wd-act="cancel"]');
    const cancels = watchReqs(pRest, (r, p) => p === "/api/world/cancel");
    await t.until(async () => (await pRest.getAttribute('.wd-foot [data-wd-act="cancel"]', "aria-disabled")) === "true", "换回任务取消键置灰");
    await pRest.locator('.wd-foot [data-wd-act="cancel"]').click({ force: true });
    await pRest.waitForTimeout(250);
    t.eq(cancels.length, 0, "换回任务强制点击取消不发 /api/world/cancel");
    t.ok(!!scanId && plans.length >= 1, "核对计划流程已完整执行");
  },

  "新建地图服与换地图区分极限模式：用极限地图新建标明极限模式并锁定困难生存，已有服换地图不说打开极限模式": async t => {
    await t.state({ world: { reset: true } });
    const page = await t.open("#/import/map");
    await page.waitForSelector(".imp-dz");
    await page.setInputFiles('input[type="file"]', fakeZip("hardcore-map.zip"));
    await page.waitForSelector(".imp-facts");
    const factsText = await page.textContent(".imp-facts");
    t.ok(factsText.includes("极限模式") && factsText.includes("困难（锁定）"), "扫描概览标明极限模式与锁定困难：" + factsText);

    // 进核心步 -> 选原版（跳过选模组步）-> 进配置步检查难度与模式锁定
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click('.s3-play[data-play="vanilla"]');
    await page.waitForSelector(".s3-vrow.is-on");
    if (await page.locator("#imp-map-ack .k-sw").count()) {
      await page.click("#imp-map-ack .k-sw");
    }
    await t.until(async () => (await page.getAttribute("#wnav .wbtn-next", "aria-disabled")) !== "true", "地图核对通过可进下一步");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector('.s3-col:has-text("游戏规则")');
    t.eq(await page.locator('.k-seg[aria-label="难度"] .k-seg-opt.is-on').getAttribute("data-value"), "hard", "极限地图配置步难度锁定为困难");
    t.eq(await page.locator('.k-seg[aria-label="默认游戏模式"] .k-seg-opt.is-on').getAttribute("data-value"), "survival", "极限地图配置步默认模式锁定为生存");
    t.ok(await page.locator('.k-seg[aria-label="难度"]').evaluate(el => el.classList.contains("is-disabled") || el.getAttribute("aria-disabled") === "true" || !!el.querySelector('[aria-disabled="true"]')), "极限地图难度分段禁用");
    t.ok(await page.locator('.k-seg[aria-label="默认游戏模式"]').evaluate(el => el.classList.contains("is-disabled") || el.getAttribute("aria-disabled") === "true" || !!el.querySelector('[aria-disabled="true"]')), "极限地图模式分段禁用");

    // 替换已有服务器地图：核对页不说新服务器会打开 hardcore=true
    await page.evaluate(h => { location.hash = h; }, instUrl(PACK, "world/map"));
    await page.waitForSelector(".wd-home");
    await page.fill(".wd-prow input", "D:\\Maps\\hardcore-map");
    await page.click('.wd-prow button[aria-label="检测地图路径"]');
    await page.waitForSelector(".wd-cand");
    await page.click('.wd-foot .k-btn-pri:has-text("下一步")');
    await page.waitForSelector(".wd-rel");
    const chkText = await page.textContent(".wd-map");
    t.ok(!chkText.includes("hardcore=true") && !chkText.includes("打开极限模式"), "已有服务器换地图不说打开极限模式：" + chkText);
  },

  "游戏内 AI：未配置 AI 显示去设置提示，高危模板默认关，非法输入拦保存，授权未开白名单提醒并可一键开启，记录展示拒执行与报错": async t => {
    // 1) 未配置 AI 时显示去设置提示
    await t.state({ gc: { reset: true }, ai: { reset: true } });
    const pNoAi = await t.open(instUrl(SURV, "ext/gameai"));
    await pNoAi.waitForSelector(".ex-gai .ex-gate");
    t.ok((await pNoAi.textContent(".ex-gai .ex-gate")).includes("AI 未配置"), "未配置 AI 时显示提示胶囊");
    await pNoAi.click('.ex-gai .ex-gate button:has-text("去设置")');
    await pNoAi.waitForSelector(".sap-h");

    // 2) 配置好 AI 且开启总开关，白名单初始关闭
    await t.state({
      gc: { reset: true, inst: { [SURV]: { whitelistOn: false, settings: { enabled: true } } } },
      ai: { reset: true, preset: "deepseek", model: "deepseek-chat", key: "sk-x" },
    });
    const page = await t.open(instUrl(SURV, "ext/gameai"));
    await page.waitForSelector(".ex-gai .ex-pane");
    const wlPosts = watchReqs(page, (r, p) => r.method() === "POST" && p.endsWith("/gameai/whitelist"));
    const gaiPuts = watchReqs(page, (r, p) => r.method() === "PUT" && p.endsWith("/gameai"));

    // 高危模板默认关闭
    for (const tpl of ["gamemode", "give", "difficulty", "seed"]) {
      t.eq(await page.getAttribute(`.ex-tr[data-tpl="${tpl}"] .k-sw`, "aria-checked"), "false", `高危模板 ${tpl} 默认关闭`);
    }

    // 尚未授权任何玩家时不显示白名单警告
    t.eq(await page.locator(".ex-gai .ex-warn").count(), 0, "未授权玩家时不显示白名单提醒");

    // 授权 Notch_CN 后出现未开启白名单提醒，弹窗默认全选可加玩家（排除已在白名单的 Steve/Alex 和不合规的 Mr-X）
    await page.click('.ex-pr[data-name="Notch_CN"] .k-sw');
    await page.waitForSelector('.ex-gai .ex-warn:has-text("未开启白名单")');
    await page.click('.ex-gai .ex-warn button:has-text("开启白名单")');
    await page.waitForSelector("#dialogs .k-dlg");
    const wlNames = await page.$$eval("#dialogs .ex-cks .k-sw-row", els =>
      els.map(e => [e.querySelector(".k-sw-lbl")?.textContent.trim(), e.querySelector(".k-sw")?.getAttribute("aria-checked")]),
    );
    t.eq(wlNames, [["Notch_CN", "true"], ["Herobrine", "true"]], "白名单弹窗默认勾选可加的 Notch_CN 和 Herobrine，排除已在名单的与不合规的 Mr-X");

    // 取消勾选 Herobrine 后确认 -> POST /gameai/whitelist 只发 ["Notch_CN"]，提醒消失
    await page.click('#dialogs .ex-cks .k-sw-row:has-text("Herobrine") .k-sw');
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => wlPosts.length === 1, "发出 POST /gameai/whitelist");
    t.eq(wlPosts[0].body, { players: ["Notch_CN"] }, "一键开启白名单只加勾选的 Notch_CN");
    await t.until(async () => (await page.locator(".ex-gai .ex-warn").count()) === 0, "开启白名单后提醒消失");

    // 手动按名授权：@ 开头被拦下，合法名 Bob_2 加入并勾上、清空输入框
    const addIn = page.locator('input[aria-label="按名称授权"]');
    await addIn.fill("@a");
    await addIn.press("Enter");
    t.ok(await page.locator(".ex-in:has(input[aria-label='按名称授权'])").evaluate(el => el.classList.contains("is-bad")), "@ 开头玩家名标红拦截");
    t.eq(await page.locator('.ex-pr[data-name="@a"]').count(), 0, "@a 未被加入列表");
    await addIn.fill("Bob_2");
    await addIn.press("Enter");
    await page.waitForSelector('.ex-pr[data-name="Bob_2"]');
    t.eq(await page.getAttribute('.ex-pr[data-name="Bob_2"] .k-sw', "aria-checked"), "true", "Bob_2 已加入并勾选");
    t.eq(await addIn.inputValue(), "", "加入后输入框清空");

    // 非法前缀（含空格）拦截保存不发 PUT /gameai
    await page.fill('[data-ex-in="prefix"] input', "@A I");
    t.eq(await page.getAttribute(".ex-gai .k-sbar-save", "aria-disabled"), "true", "含空格前缀禁用保存键");
    await page.click(".ex-gai .k-sbar-save", { force: true });
    await page.waitForTimeout(200);
    t.eq(gaiPuts.length, 0, "含非法前缀时不发 PUT /gameai");

    // 恢复前缀、填缺命名分组的非法正则 -> 同样拦下保存
    await page.fill('[data-ex-in="prefix"] input', "@AI");
    await page.click('.ex-gai .ex-top .k-seg-opt[data-value="test"]');
    await page.waitForSelector('[data-ex-in="pattern"] input');
    await page.fill('[data-ex-in="pattern"] input', "^hello$");
    t.eq(await page.getAttribute(".ex-gai .k-sbar-save", "aria-disabled"), "true", "缺命名分组的正则禁用保存键");
    await page.click(".ex-gai .k-sbar-save", { force: true });
    await page.waitForTimeout(200);
    t.eq(gaiPuts.length, 0, "非法正则时不发 PUT /gameai");
    await page.click(".ex-gai .k-sbar-discard");

    // 问答记录：显示拒绝执行的命令与原因，及调用失败报错
    await page.click('.ex-gai .ex-top .k-seg-opt[data-value="log"]');
    await page.waitForSelector(".ex-rec");
    const badCmd = await page.textContent(".ex-cmd.is-bad");
    t.ok(badCmd.includes("/op Steve") && badCmd.includes("未执行：") && badCmd.includes("永远不允许"), "问答记录写出未执行命令和原因：" + badCmd);
    const errRec = await page.textContent(".ex-rec .ex-err");
    t.ok(errRec.includes("dial tcp: i/o timeout"), "问答记录写出失败原因：" + errRec);
  },

  "AI 伙伴：客户端与复制说明写明整合包要求，未装禁开关、运行中更新拦下、弹窗校验与停下/全部停下/移除掉落背包和禁挖区域增改删": async t => {
    t.allowErrors = true; // 重名刷出主动触发后端 400，末尾校验无未捕获脚本错
    // 1) 缺模组：总开关禁用，好友客户端与复制文本写明整合包要求
    await t.state({ cp: { reset: true }, ai: { reset: true, preset: "deepseek", model: "deepseek-chat", key: "sk-x" } });
    const page = await t.open(instUrl(PACK, "ext/companion"));
    await page.waitForSelector(".ex-cpn .ex-pane");
    const cpPuts = watchReqs(page, (r, p) => r.method() === "PUT" && p.endsWith("/companion/settings"));
    t.eq(await page.getAttribute(".ex-cpn .ex-top .k-sw", "aria-disabled"), "true", "没装伙伴模组时总开关禁用");
    await page.click(".ex-cpn .ex-top .k-sw", { force: true });
    await page.waitForTimeout(200);
    t.eq(cpPuts.length, 0, "未装模组强制点总开关不发 PUT");

    const noteTxt = await page.textContent(".ex-cpn .ex-note");
    t.ok(noteTxt.includes("整合包") && noteTxt.includes("同一版本的整合包"), "好友的客户端说明写明整合包要求：" + noteTxt);
    await page.evaluate(() => {
      window.__copied = [];
      Object.defineProperty(navigator, "clipboard", {
        configurable: true,
        value: { writeText: async s => { window.__copied.push(s); } },
      });
    });
    await page.click('button[aria-label="复制给好友的说明"]');
    await t.until(async () => (await page.evaluate(() => window.__copied.length)) === 1, "写入剪贴板");
    const guide = await page.evaluate(() => window.__copied[0]);
    t.ok(guide.includes("整合包") && guide.includes("安装同一版本的整合包") && guide.includes("MineDeck Companion"), "复制给好友的说明包含整合包提醒：" + guide);

    // 2) 运行中存在需替换的旧版模组：更新按钮置灰并拦下安装请求
    await t.state({
      inst: { name: PACK, status: "running" },
      cp: {
        reset: true,
        inst: {
          [PACK]: {
            mods: {
              minedeck_companion: { state: "outdated", version: "0.0.9", files: [{ file: "minedeck-companion-forge-1.20.1-0.0.9.jar", version: "0.0.9", keep: false }] },
            },
          },
        },
      },
    });
    const pUpd = await t.open(instUrl(PACK, "ext/companion"));
    await pUpd.waitForSelector('[data-act="cp-install"]');
    const installs = watchReqs(pUpd, (r, p) => r.method() === "POST" && p.endsWith("/companion/install"));
    t.eq(await pUpd.getAttribute('[data-act="cp-install"]', "aria-disabled"), "true", "运行中更新旧模组按钮置灰");
    await pUpd.click('[data-act="cp-install"]', { force: true });
    await pUpd.waitForTimeout(200);
    t.eq(installs.length, 0, "运行中强制点更新不发安装请求");

    // 3) 运行中已装已开（live）：刷出校验与重名、单停与全部停止、移除默认取消且勾选掉落背包、设置校验与禁挖区域增改删
    await t.state({
      inst: { name: PACK, status: "running" },
      cp: { reset: true, inst: { [PACK]: { mods: CP_INSTALLED, settings: { enabled: true, exists: true } } } },
    });
    const pLive = await t.open(instUrl(PACK, "ext/companion"));
    await pLive.waitForSelector('[data-act="spawn"]');
    const spawns = watchReqs(pLive, (r, p) => r.method() === "POST" && p.endsWith("/companion/spawn"));
    const stops = watchReqs(pLive, (r, p) => r.method() === "POST" && p.endsWith("/companion/stop"));
    const despawns = watchReqs(pLive, (r, p) => r.method() === "POST" && p.endsWith("/companion/despawn"));

    await pLive.click('[data-act="spawn"]');
    await pLive.waitForSelector("#dialogs .k-dlg");
    await pLive.fill('#dialogs input[aria-label="名字"]', "小 方");
    await pLive.click('#dialogs [data-key="ok"]');
    await pLive.waitForSelector("#dialogs .k-dlg-err:not([hidden])");
    t.ok((await pLive.textContent("#dialogs .k-dlg-err")).includes("空格"), "伙伴名含空格就地提示");
    t.eq(spawns.length, 0, "含空格名字不发刷出请求");

    await pLive.fill('#dialogs input[aria-label="名字"]', "小方");
    await pLive.fill('#dialogs input[aria-label="主人"]', "Steve");
    await pLive.click('#dialogs [data-key="ok"]');
    await t.until(() => spawns.length === 1, "发出刷出请求");
    t.eq(spawns[0].body, { name: "小方", owner: "Steve", near: "" }, "刷出请求体正确");
    await pLive.waitForSelector(".ex-cr");
    await t.until(async () => (await pLive.locator("#dialogs .k-mask").count()) === 0, "等待首个刷出弹窗退场");

    // 重名弹窗就地报错不关框
    await pLive.click('[data-act="spawn"]');
    await pLive.waitForSelector("#dialogs .k-mask:not(.is-leave) .k-dlg");
    await pLive.fill('#dialogs .k-mask:not(.is-leave) input[aria-label="名字"]', "小方");
    await pLive.click('#dialogs .k-mask:not(.is-leave) [data-key="ok"]');
    await pLive.waitForSelector("#dialogs .k-mask:not(.is-leave) .k-dlg-err:not([hidden])");
    t.ok((await pLive.textContent("#dialogs .k-mask:not(.is-leave) .k-dlg-err")).includes("小方"), "重名伙伴就地报错");
    await pLive.click('#dialogs .k-mask:not(.is-leave) [data-key="cancel"]');
    await t.until(async () => (await pLive.locator("#dialogs .k-mask").count()) === 0, "关闭重名弹窗");

    // 派任务后单停发 { companion: 1 }，再派任务点「全部停止」发 { all: true }
    await t.state({ cp: { busy: true } });
    await pLive.reload();
    await pLive.waitForSelector('.ex-cr button:has-text("停止")');
    await pLive.click('.ex-cr button:has-text("停止")');
    await t.until(() => stops.length === 1, "停止单个伙伴");
    t.eq(stops[0].body, { companion: 1 }, "单停发送 companion:1");

    await t.state({ cp: { busy: true } });
    await pLive.reload();
    await pLive.waitForSelector('button:has-text("全部停止"):not([disabled])');
    await pLive.click('button:has-text("全部停止")');
    await t.until(() => stops.length === 2, "全部停止伙伴");
    t.eq(stops[1].body, { all: true }, "全部停止发送 all:true");

    // 移除伙伴：默认聚焦取消，勾选掉落背包后确认发 drop:true
    await pLive.click('.ex-cr button[aria-label="移除伙伴 小方"]');
    await pLive.waitForSelector("#dialogs .k-dlg");
    t.eq(await pLive.evaluate(() => document.activeElement?.textContent.trim()), "取消", "移除伙伴确认框默认聚焦取消");
    await pLive.click('#dialogs .k-sw-row:has-text("掉落") .k-sw');
    await pLive.click('#dialogs [data-key="ok"]');
    await t.until(() => despawns.length === 1, "发出移除请求");
    t.eq(despawns[0].body, { companion: 1, drop: true }, "勾选掉落背包后发 drop:true");
    await t.until(async () => (await pLive.locator(".ex-cr").count()) === 0, "移除后列表清空");

    // 设置分段：非法生物 ID 拦截、禁挖区域非法名/越界坐标拦截、添加→编辑改自定义维度→删除确认
    await pLive.click('.ex-cpn .ex-top .k-seg-opt[data-value="set"]');
    await pLive.waitForSelector('input[aria-label="添加禁止攻击的生物"]');
    await pLive.fill('input[aria-label="添加禁止攻击的生物"]', "Villager!");
    await pLive.press('input[aria-label="添加禁止攻击的生物"]', "Enter");
    t.ok(await pLive.locator(".ex-in:has(input[aria-label='添加禁止攻击的生物'])").evaluate(el => el.classList.contains("is-bad")), "非法生物 ID 标红拦截");

    await pLive.click('[data-act="zone-add"]');
    await pLive.waitForSelector("#dialogs .k-dlg");
    await pLive.fill('#dialogs input[aria-label="区域名称"]', "我的家");
    await pLive.click('#dialogs [data-key="ok"]');
    await pLive.waitForSelector("#dialogs .k-dlg-err:not([hidden])");
    t.ok((await pLive.textContent("#dialogs .k-dlg-err")).includes("字母"), "非法区域名拦下");

    await pLive.fill('#dialogs input[aria-label="区域名称"]', "base");
    for (const [lbl, val] of [["角 1 x", "-10"], ["角 1 y", "-64"], ["角 1 z", "-10"], ["角 2 x", "10"], ["角 2 y", "3200"], ["角 2 z", "10"]]) {
      await pLive.fill(`#dialogs input[aria-label="${lbl}"]`, val);
    }
    await pLive.click('#dialogs [data-key="ok"]');
    t.ok((await pLive.textContent("#dialogs .k-dlg-err")).includes("y"), "越界 y 坐标拦下");
    // 添加合法禁挖区域 base -> 删除取消不删 -> 点击编辑改名 home 与自定义维度 -> 再加 temp 并确认删除 -> 保存校验最终提交仅含 home
    const cpSetPuts = watchReqs(pLive, (r, p) => r.method() === "PUT" && p.endsWith("/companion/settings"));
    await pLive.fill('#dialogs input[aria-label="角 2 y"]', "320");
    await pLive.click('#dialogs [data-key="ok"]');
    await pLive.waitForSelector('.ex-zr[data-zone="base"]');
    await t.until(async () => (await pLive.locator("#dialogs .k-mask").count()) === 0, "等待添加区域弹窗退场");

    // 删除弹窗点取消不删
    await pLive.click('.ex-zr[data-zone="base"] button[aria-label="删除禁挖区域 base"]');
    await pLive.waitForSelector("#dialogs .k-mask:not(.is-leave) .k-dlg");
    await pLive.click('#dialogs .k-mask:not(.is-leave) [data-key="cancel"]');
    await t.until(async () => (await pLive.locator("#dialogs .k-mask").count()) === 0, "取消删除禁挖区域");
    t.eq(await pLive.locator('.ex-zr[data-zone="base"]').count(), 1, "取消删除后区域仍在");

    // 点击区域行编辑：改名为 home、换自定义维度
    await pLive.click('.ex-zr[data-zone="base"]');
    await pLive.waitForSelector("#dialogs .k-mask:not(.is-leave) .k-dlg");
    await pLive.fill('#dialogs .k-mask:not(.is-leave) input[aria-label="区域名称"]', "home");
    await pLive.click('#dialogs .k-mask:not(.is-leave) button[aria-label="维度"]');
    await pLive.click('#menus .k-menu-it:has-text("其他")');
    await pLive.fill('#dialogs .k-mask:not(.is-leave) input[aria-label="维度 ID"]', "twilightforest:twilight_forest");
    await pLive.click('#dialogs .k-mask:not(.is-leave) [data-key="ok"]');
    await pLive.waitForSelector('.ex-zr[data-zone="home"]');
    await t.until(async () => (await pLive.locator("#dialogs .k-mask").count()) === 0, "等待编辑区域弹窗退场");

    // 再添一个临时区域并确认删除，最终保存只提交 home
    await pLive.click('[data-act="zone-add"]');
    await pLive.waitForSelector("#dialogs .k-mask:not(.is-leave) .k-dlg");
    await pLive.fill('#dialogs .k-mask:not(.is-leave) input[aria-label="区域名称"]', "temp");
    for (const [lbl, val] of [["角 1 x", "0"], ["角 1 y", "0"], ["角 1 z", "0"], ["角 2 x", "5"], ["角 2 y", "5"], ["角 2 z", "5"]]) {
      await pLive.fill(`#dialogs .k-mask:not(.is-leave) input[aria-label="${lbl}"]`, val);
    }
    await pLive.click('#dialogs .k-mask:not(.is-leave) [data-key="ok"]');
    await pLive.waitForSelector('.ex-zr[data-zone="temp"]');
    await t.until(async () => (await pLive.locator("#dialogs .k-mask").count()) === 0, "等待 temp 弹窗退场");
    await pLive.click('.ex-zr[data-zone="temp"] button[aria-label="删除禁挖区域 temp"]');
    await pLive.waitForSelector("#dialogs .k-mask:not(.is-leave) .k-dlg");
    await pLive.click('#dialogs .k-mask:not(.is-leave) [data-key="ok"]');
    await t.until(async () => (await pLive.locator('.ex-zr[data-zone="temp"]').count()) === 0, "确认删除后移除 temp");

    await pLive.click(".ex-cpn .k-sbar-save");
    await t.until(() => cpSetPuts.length === 1, "发出保存 AI 伙伴设置请求");
    t.eq(cpSetPuts[0].body.addZones, [{ name: "home", dim: "twilightforest:twilight_forest", min: [-10, -64, -10], max: [10, 320, 10] }], "保存提交编辑后的自定义维度区域且不含已删区域");
    await t.until(async () => !(await pLive.locator(".ex-cpn .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "保存后保存条变干净");
    t.eq(t.errors.filter(e => !e.includes("Failed to load resource")), [], "不应有未捕获脚本错");
  },

  "音乐共享：缺 SVC 直接安装并解锁桥接，缺桥接拦开播，运行中安装标重启生效且拦开播，下载失败报原因并恢复按钮": async t => {
    // 1) 停服且缺 SVC：直接给安装键且禁用桥接安装；装好后刷新清单、解锁桥接、不标重启生效；桥接未装时拦开播
    await t.state({ inst: { name: PACK, status: "stopped" }, music: { reset: true, inst: { [PACK]: { svc: false, bridge: "" } } } });
    const page = await t.open(instUrl(PACK, "ext/music"));
    await page.waitForSelector('[data-act="install-svc"]');
    const svcPosts = watchReqs(page, (r, p) => r.method() === "POST" && p.endsWith("/music/svc"));
    const starts = watchReqs(page, (r, p) => r.method() === "POST" && p.endsWith("/music/start"));

    t.eq(await page.getAttribute('[data-act="install-bridge"]', "aria-disabled"), "true", "没装 SVC 时桥接模组安装禁用");
    await page.click('[data-act="install-svc"]');
    await t.until(() => svcPosts.length === 1, "发出安装 SVC 请求");
    await t.until(async () => (await page.textContent('[data-ck="svc"]')).includes("1.20.1-2.6.27"), "装好后清单刷新出 SVC 版本");
    t.eq(await page.locator('[data-act="install-svc"]').count(), 0, "装好后不再显示 SVC 安装按钮");
    t.eq(await page.getAttribute('[data-act="install-bridge"]', "aria-disabled"), null, "装好 SVC 后桥接模组解锁可安装");
    t.ok(!(await page.textContent('[data-ck="svc"]')).includes("重启生效"), "停服安装不标重启生效");

    // 切为运行中但桥接未装：开始广播置灰并提示先装桥接，强点不发 start
    await t.state({ inst: { name: PACK, status: "running" } });
    await t.until(async () => ((await page.getAttribute('[data-act="start-cast"]', "data-tip")) || "").includes("桥接模组"), "缺桥接时开始广播提示先装桥接", 6000);
    t.eq(await page.getAttribute('[data-act="start-cast"]', "aria-disabled"), "true", "缺桥接时开始广播置灰");
    await page.click('[data-act="start-cast"]', { force: true });
    await page.waitForTimeout(200);
    t.eq(starts.length, 0, "缺桥接强制点开播不发 /music/start");

    // 2) 运行中安装 SVC：标「重启生效」且开始广播因需重启被拦下
    await t.state({ inst: { name: PACK, status: "running" }, music: { reset: true, inst: { [PACK]: { svc: false, bridge: "main" } } } });
    const pRun = await t.open(instUrl(PACK, "ext/music"));
    await pRun.waitForSelector('[data-act="install-svc"]');
    const startsRun = watchReqs(pRun, (r, p) => r.method() === "POST" && p.endsWith("/music/start"));
    await pRun.click('[data-act="install-svc"]');
    await t.until(async () => (await pRun.textContent('[data-ck="svc"]')).includes("重启生效"), "运行中装好 SVC 标重启生效");
    t.eq(await pRun.getAttribute('[data-act="start-cast"]', "aria-disabled"), "true", "SVC 未重启时开始广播置灰");
    t.ok(((await pRun.getAttribute('[data-act="start-cast"]', "data-tip")) || "").includes("重启服务器"), "开始广播提示需重启服务器");
    await pRun.click('[data-act="start-cast"]', { force: true });
    await pRun.waitForTimeout(200);
    t.eq(startsRun.length, 0, "未重启强制点开播不发 /music/start");

    // 3) 下载失败：报出后端原因且按钮恢复可点
    t.allowErrors = true; // 502 会记入浏览器控制台 failed to load resource
    await t.state({
      inst: { name: PACK, status: "stopped" },
      music: { reset: true, inst: { [PACK]: { svc: false, svcFail: "在 Modrinth 上查 Simple Voice Chat 的版本失败：连接超时（检查网络或代理后再试）" } } },
    });
    const pFail = await t.open(instUrl(PACK, "ext/music"));
    await pFail.waitForSelector('[data-act="install-svc"]');
    await pFail.click('[data-act="install-svc"]');
    await t.until(async () => (await pFail.textContent("#toasts")).includes("连接超时"), "下载失败弹窗报出原因");
    t.eq(await pFail.locator('[data-act="install-svc"]').isDisabled(), false, "失败后安装按钮恢复可点");
    t.ok((await pFail.textContent('[data-act="install-svc"]')).includes("安装"), "失败后按钮恢复「安装」文案");
    const scriptErrs = t.errors.filter(e => !e.includes("Failed to load resource"));
    t.eq(scriptErrs, [], "不应有未捕获脚本错误");
  },

  "音乐共享：局域网不列音源不给开始但能停播；选第二音源发对应 pid、整机确认默认取消且记住、非法输入拦下与音量即时保存": async t => {
    await t.state({ inst: { name: PACK, status: "running" }, music: { reset: true, inst: { [PACK]: { bridge: "main" } } } });
    const page = await t.open(instUrl(PACK, "ext/music"), { setup: ctx => ctx.clock.install() });
    await page.waitForSelector('.ex-src[data-pid="5120"]');
    const starts = watchReqs(page, (r, p) => r.method() === "POST" && p.endsWith("/music/start"));
    const srcReqs = watchReqs(page, (r, p) => r.method() === "GET" && p === "/api/music/sources");

    // 1) 切选第 2 个程序（QQMusic.exe, pid 5120）开播 -> 请求带对应 pid 与 exe，广播中不再轮询 /api/music/sources
    await page.click('.ex-src[data-pid="5120"]');
    await page.click('[data-act="start-cast"]');
    await page.waitForSelector(".ex-live");
    t.eq(starts[0].body, { mode: "process", pid: 5120, exe: "QQMusic.exe" }, "按所选第 2 个程序发 pid 和 exe");
    const srcCountAtLive = srcReqs.length;
    const [poll] = await Promise.all([
      page.waitForResponse(r => r.request().method() === "GET" && new URL(r.url()).pathname.endsWith("/music")),
      page.clock.fastForward(2300),
    ]);
    await poll.finished();
    await page.evaluate(() => new Promise(requestAnimationFrame));
    t.eq(srcReqs.length, srcCountAtLive, "广播中轮询不再请求 /api/music/sources");

    // 2) 局域网打开：能看到正在广播并停止，停止后不列音源、不给开始
    await t.state({ local: false, music: { local: false } });
    const pLan = await t.open(instUrl(PACK, "ext/music"));
    const lanSrcs = watchReqs(pLan, (r, p) => r.method() === "GET" && p === "/api/music/sources");
    const lanStarts = watchReqs(pLan, (r, p) => r.method() === "POST" && p.endsWith("/music/start"));
    await pLan.waitForSelector('[data-act="stop-cast"]');
    t.eq(await pLan.locator(".ex-live").count(), 1, "局域网看得到主机正在广播");
    await pLan.click('[data-act="stop-cast"]');
    await pLan.waitForSelector('[data-act="start-cast"]');
    t.eq(await pLan.getAttribute('[data-act="start-cast"]', "aria-disabled"), "true", "局域网开始广播置灰");
    t.ok((await pLan.textContent(".ex-why")).includes("仅支持在本机操作"), "局域网写出仅支持本机操作");
    await pLan.click('[data-act="start-cast"]', { force: true });
    await pLan.waitForTimeout(400);
    t.eq(lanStarts.length, 0, "局域网强制点开始不发 /music/start");
    t.eq(lanSrcs.length, 0, "局域网从未请求 /api/music/sources");

    // 3) 整机录音首次确认（默认聚焦取消、取消不发 confirm-system 与 start；确认过一次后再次开播不再弹窗）
    await t.state({ local: true, music: { local: true, systemConfirmed: false } });
    const pSys = await t.open(instUrl(PACK, "ext/music"));
    await pSys.waitForSelector(".ex-mus .ex-src");
    const sysConfirms = watchReqs(pSys, (r, p) => r.method() === "POST" && p === "/api/music/confirm-system");
    const sysStarts = watchReqs(pSys, (r, p) => r.method() === "POST" && p.endsWith("/music/start"));
    const setPuts = watchReqs(pSys, (r, p) => r.method() === "PUT" && p.endsWith("/music/settings"));
    const vhPuts = watchReqs(pSys, (r, p) => r.method() === "PUT" && p.endsWith("/music/voicehost"));

    await pSys.click('.ex-mus .k-seg[aria-label="采集方式"] .k-seg-opt[data-value="system"]');
    await pSys.click('[data-act="start-cast"]');
    await pSys.waitForSelector("#dialogs .k-dlg");
    t.eq(await pSys.evaluate(() => document.activeElement?.textContent.trim()), "取消", "整机录音确认框默认聚焦取消");
    await pSys.click('#dialogs [data-key="cancel"]');
    await t.until(async () => (await pSys.locator("#dialogs .k-mask:not(.is-leave)").count()) === 0, "取消整机录音框");
    t.eq(sysConfirms.length, 0, "取消不发 confirm-system");
    t.eq(sysStarts.length, 0, "取消不发 start");

    await pSys.click('[data-act="start-cast"]');
    await pSys.waitForSelector("#dialogs .k-dlg");
    await pSys.click('#dialogs [data-key="ok"]');
    await pSys.waitForSelector(".ex-live");
    t.eq(sysConfirms.length, 1, "确认后发 confirm-system");
    t.eq(sysStarts.length, 1, "确认后发 start");
    t.eq(sysStarts[0].body.mode, "system", "整机录音以 system 模式开播");
    await pSys.waitForSelector("#dialogs .k-dlg", { state: "detached" }); // 等刚才的框退场，下面要数有没有再弹
    await pSys.click('[data-act="stop-cast"]');
    await pSys.waitForSelector('[data-act="start-cast"]');

    // 第二次直接开播，不再弹确认框
    await pSys.click('[data-act="start-cast"]');
    await pSys.waitForSelector(".ex-live");
    t.eq(await pSys.locator("#dialogs .k-dlg").count(), 0, "确认过一次后不再弹整机警告框");
    t.eq(sysConfirms.length, 1, "不重复发 confirm-system");
    t.eq(sysStarts.length, 2, "直接发出第二次 start");
    await pSys.click('[data-act="stop-cast"]');
    await pSys.waitForSelector('[data-act="start-cast"]');

    // 4) 非法排除玩家名与非法手动 voice_host 就地拦下不发请求；音量滑杆键盘调整即时发 PUT
    await pSys.fill('input[aria-label="我在游戏里的名字"]', "Steve:1");
    await pSys.click('[data-act="save-exclude"]');
    t.ok(await pSys.locator(".ex-in:has(input[aria-label='我在游戏里的名字'])").evaluate(el => el.classList.contains("is-bad")), "非法排除名标红拦截");
    t.eq(setPuts.length, 0, "非法排除名不发 PUT /music/settings");

    await pSys.click('[data-act="vh-menu"]');
    await pSys.click('#menus .k-menu-it:has-text("手动填写 voice_host")');
    await pSys.waitForSelector("#menus .ex-pop input");
    await pSys.fill("#menus .ex-pop input", "不是地址!");
    await pSys.click("#menus .ex-pop .k-btn-ico");
    t.ok(await pSys.locator("#menus .ex-pop .ex-in").evaluate(el => el.classList.contains("is-bad")), "非法 voice_host 标红拦截");
    t.eq(vhPuts.length, 0, "非法 voice_host 不发 PUT /music/voicehost");
    await pSys.keyboard.press("Escape");

    await pSys.focus(".ex-sl");
    await pSys.keyboard.press("ArrowRight");
    await t.until(() => setPuts.length === 1, "调音量即时发 PUT /music/settings");
    t.eq(setPuts[0].body, { volume: 105 }, "音量步进保存为 105");
  },

  "AI 伙伴：状态轮询触发后，删除已保存的禁挖区域仍能移除并可保存": async t => {
    const CP_INSTALLED = {
      minedeck_companion: { state: "ok", version: "0.1.0", files: [{ file: "minedeck-companion.jar", version: "0.1.0", keep: true }] },
      baritone: { state: "ok", version: "1.10.2", files: [{ file: "baritone.jar", version: "1.10.2", keep: true }] },
      architectury: { state: "ok", version: "9.2.14", files: [{ file: "architectury.jar", version: "9.2.14", keep: true }] },
    };
    await t.state({
      inst: { name: PACK, status: "running" },
      cp: {
        reset: true,
        inst: {
          [PACK]: {
            mods: CP_INSTALLED,
            settings: {
              enabled: true,
              exists: true,
              zones: [{ name: "home", dim: "minecraft:overworld", min: [-10, 0, -10], max: [10, 64, 10] }],
            },
          },
        },
      },
    });
    const page = await t.open(instUrl(PACK, "ext/companion"));
    await page.waitForSelector(".ex-cpn .ex-top");
    let polls = 0;
    page.on("response", r => {
      if (r.request().method() === "GET" && decodeURIComponent(new URL(r.url()).pathname).endsWith("/companion")) polls++;
    });
    await page.click('.ex-cpn .ex-top .k-seg-opt[data-value="set"]');
    await page.waitForSelector('.ex-zr[data-zone="home"]');
    await t.until(() => polls >= 1, "等待 3 秒后台状态轮询完成一次", 6000);

    await page.click('.ex-zr[data-zone="home"] button[aria-label="删除禁挖区域 home"]');
    await page.waitForSelector("#dialogs .k-mask:not(.is-leave) .k-dlg");
    await page.click('#dialogs .k-mask:not(.is-leave) [data-key="ok"]');
    await t.until(async () => (await page.locator('.ex-zr[data-zone="home"]').count()) === 0, "轮询后确认删除已保存禁挖区域应将其移除", 2000);
  },

  "启动与内存：未改最大内存只改 JVM 参数时，预览与保存都保留原有最小内存": async t => {
    await t.state({ inst: { name: PACK, xmsMb: 2048 } });
    const page = await t.open(instUrl(PACK, "settings/jvm"));
    await page.waitForSelector(".st-jv .st-jr");

    await page.click('.st-jr:has-text("-XX:+UseG1GC") .st-jx');
    await t.until(async () => (await page.locator(".st-jr").count()) === 0, "删除原参数");
    await page.fill(".st-jadd input", "-XX:+UseZGC");
    await page.press(".st-jadd input", "Enter");

    await page.click('.st-hb[data-act="preview"]');
    await page.waitForSelector(".st-pvp .st-pvt .st-a");
    const pvBefore = await page.textContent(".st-pvp .st-pvt");
    t.ok(pvBefore.includes("-XX:+UseZGC") && pvBefore.includes("-Xms2048M") && !pvBefore.includes("-Xms1024M"),
      "未改最大内存时预览应保留原有 -Xms2048M：" + pvBefore);
    await page.keyboard.press("Escape");

    await page.click(".st-jv .k-sbar-save");
    await t.until(async () => !(await page.locator(".st-jv .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "保存完成");
    await page.click('.st-hb[data-act="preview"]');
    await page.waitForSelector(".st-pvp .st-pvt .st-a");
    const pvAfter = await page.textContent(".st-pvp .st-pvt");
    t.eq(pvAfter, pvBefore, "保存后预览与保存前一致");
  },

  "启动与内存：同名非官方 log4j 配置在预览浮层里也写出等于没防及处理办法": async t => {
    const FIX = ["-Dlog4j2.formatMsgNoLookups=true", "-Dlog4j.configurationFile=log4j2_112-116.xml"];
    await t.state({
      legacy: {
        name: PACK, mc: "1.16.5",
        extraJvm: ["-Dlog4j2.formatMsgNoLookups=true"],
        forceFlags: FIX, customLog4jXml: "log4j2_112-116.xml",
      },
    });
    const page = await t.open(instUrl(PACK, "settings/jvm"));
    await page.waitForSelector(".st-jv .st-jr");
    await page.fill(".st-jadd input", "-XX:+UseG1GC");
    await page.press(".st-jadd input", "Enter");

    await page.click('.st-hb[data-act="preview"]');
    await page.waitForSelector(".st-pvp .st-pvt .st-a");
    const cmdText = await page.textContent(".st-pvp .st-pvt");
    const popText = await page.textContent(".st-pvp");
    t.ok(cmdText.includes("-Dlog4j2.formatMsgNoLookups=true") && !cmdText.includes("-Dlog4j.configurationFile=log4j2_112-116.xml"), "预览命令行不强加引用：" + cmdText);
    t.ok(popText.includes("等于没防") && popText.includes("log4j2_112-116.xml"), "预览浮层应展示后端返回的等于没防提示：" + popText);
  },

  "地图：换地图卡住时列出要检查的文件夹，局域网只显示在这台电脑上查看不露本机路径": async t => {
    await t.state({ local: true, world: { reset: true, inst: { [PACK]: WI_STUCK } } });
    const pLoc = await t.open(instUrl(PACK, "world/map"));
    await pLoc.waitForSelector(".wd-dz.is-hold");
    const locTxt = await pLoc.textContent(".wd-map");
    t.ok(locTxt.includes("D:\\MineDeck\\servers\\create-pack\\world") && locTxt.includes("w9aa10001\\old\\world"),
      "本机卡住时应列出需要检查的文件夹路径：" + locTxt);

    await t.state({ local: false, world: { reset: true, inst: { [PACK]: WI_STUCK } } });
    const pLan = await t.open(instUrl(PACK, "world/map"));
    await pLan.waitForSelector(".wd-dz.is-hold");
    const lanTxt = await pLan.textContent(".wd-map");
    t.ok(lanTxt.includes("在这台电脑上查看") && !lanTxt.includes("D:\\MineDeck"),
      "局域网卡住时不露本机路径并提示在这台电脑上查看：" + lanTxt);
  },

  "地图：读不出来的恢复点不硬拼零值时间和空来源，且直接写出错误原因和文件夹路径": async t => {
    const BAD = "D:\\MineDeck\\servers\\create-pack\\.minedeck\\world-import\\w0bad0001";
    await t.state({
      local: true,
      world: {
        reset: true,
        inst: {
          [PACK]: {
            busy: "换地图的记录读不出来，已暂停启动",
            points: [{
              id: "w0bad0001", state: "unreadable", created: "0001-01-01T00:00:00Z",
              source: "", candidate: "", levelName: "", hasOld: false, oldBytes: 5e8, keptBytes: 0,
              error: "unexpected end of JSON input", stuck: [BAD],
            }],
          },
        },
      },
    });
    const page = await t.open(instUrl(PACK, "world/map"));
    await page.waitForSelector('.wd-pt[data-pt-id="w0bad0001"]');
    const rowTxt = await page.textContent('.wd-pt[data-pt-id="w0bad0001"]');
    t.ok(!/\b0*1-01-01\b/.test(rowTxt) && !rowTxt.includes("导入 ·"), "读不出来的记录不应硬拼零值日期和「导入 ·」：" + rowTxt);
    t.ok(rowTxt.includes("unexpected end of JSON input") && rowTxt.includes(BAD),
      "读不出来的记录应展示错误原因与文件夹路径：" + rowTxt);
  },

  "地图导入：像世界但一张都不能用（只有 level.dat_old）时，页面展示候选里的具体原因和修复办法": async t => {
    await t.state({ world: { reset: true } });
    const page = await t.open(instUrl(PACK, "world/map"));
    await page.waitForSelector(".wd-home");
    await page.fill(".wd-prow input", "D:\\Maps\\damaged-world");
    await page.click('.wd-prow button[aria-label="检测地图路径"]');
    await t.until(async () => (await page.locator(".wd-cand, .wd-dz.is-bad").count()) > 0, "扫描结束");
    const body = await page.textContent(".wd-map");
    t.ok(body.includes("level.dat_old") && body.includes("改名成 level.dat"),
      "应把候选里的具体原因和解决办法展示给用户：" + body);
  },

  "地图导入：选择 RAR 压缩包在上传前就地拦下，不发 /api/world/upload": async t => {
    await t.state({ world: { reset: true } });
    const page = await t.open(instUrl(PACK, "world/map"));
    await page.waitForSelector(".wd-home");
    const uploads = [];
    page.on("request", r => { if (r.method() === "POST" && new URL(r.url()).pathname === "/api/world/upload") uploads.push(r.url()); });

    await page.setInputFiles('.wd-dz input[type="file"]', { name: "map.rar", mimeType: "application/octet-stream", buffer: Buffer.from("Rar!") });
    await page.waitForTimeout(300);
    t.eq(uploads.length, 0, "RAR 应在上传前拦下，不应发 /api/world/upload");
    t.ok((await page.textContent(".wd-dz")).includes("RAR"), "就地说明不支持 RAR");
  },

  "定时任务：不同文件夹已有两条相同任务时删一条只算一项、另一条不标未保存、保存只删那一条": async t => {
    await t.startMock();
    await apiJson(t, `/api/instances/${encodeURIComponent(SURV)}/policies`, {
      method: "PUT",
      body: JSON.stringify({
        addSchedules: [
          { type: "backup", every: 60, group: "存档" },
          { type: "backup", every: 60, group: "备份" },
        ],
      }),
    });
    const page = await t.open(instUrl(SURV, "tasks"));
    await page.waitForSelector('.tk-fd[data-folder="存档"]');
    await page.waitForSelector('.tk-fd[data-folder="备份"]');
    const puts = [];
    page.on("request", r => {
      if (r.method() === "PUT" && decodeURIComponent(new URL(r.url()).pathname).endsWith("/policies")) {
        puts.push(JSON.parse(r.postData()));
      }
    });

    // 删掉「存档」文件夹里的那一条每小时备份
    const archRow = page.locator('.tk-fd[data-folder="存档"] + .tk-row');
    await archRow.hover();
    await archRow.locator(".tk-more").click({ force: true });
    await page.click('#menus .k-menu-it:has-text("删除")');
    await t.until(async () => (await page.locator('.tk-fd[data-folder="存档"]').count()) === 0, "存档文件夹消失");

    t.ok((await page.textContent(".tk .k-sbar-count")).includes("1 项修改未保存"),
      "删一条只应算 1 项未保存，实际：" + await page.textContent(".tk .k-sbar-count"));
    const keepRow = page.locator('.tk-fd[data-folder="备份"] + .tk-row');
    t.ok(!(await keepRow.evaluate(el => el.classList.contains("is-draft"))), "备份文件夹里没动的那条不应标未保存");

    await page.click(".tk .k-sbar-save");
    await t.until(() => puts.length === 1, "发出保存请求");
    t.eq(puts[0], { removeSchedules: [{ type: "backup", every: 60, group: "存档" }] }, "只删存档里那一条");

    // 删掉每天 04:00 再原样加回：不算修改
    const r04 = page.locator('.tk-row:has-text("每天 04:00")');
    await r04.hover();
    await r04.locator(".tk-more").click({ force: true });
    await page.click('#menus .k-menu-it:has-text("删除")');
    t.ok((await page.textContent(".tk .k-sbar-count")).includes("1 项修改未保存"), "删掉 04:00 算 1 项");
    await page.fill(".tk-at .tk-in", "04:00");
    await page.click(".tk-addb");
    t.ok(!(await page.locator(".tk .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "原样加回后恢复干净不算修改");
  },

  "定时任务：新建文件夹就地拦截控制字符与超过 32 字，不关闭输入": async t => {
    const page = await t.open(instUrl(SURV, "tasks"));
    await page.waitForSelector(".tk-row");
    const r04 = page.locator('.tk-row:has-text("每天 04:00")');
    await r04.hover();
    await r04.locator(".tk-more").click({ force: true });
    await page.click('#menus [data-new-folder="1"]');
    await page.waitForSelector("#menus .tk-nf-in");

    // 控制字符
    await page.$eval("#menus .tk-nf-in", el => { el.value = "a\u0001b"; el.dispatchEvent(new Event("input", { bubbles: true })); });
    await page.press("#menus .tk-nf-in", "Enter");
    t.eq(await page.locator("#menus .k-menu:not(.is-leave) .tk-nf-in").count(), 1, "含控制字符时不应关闭菜单输入框");
    t.ok(await page.locator("#menus .k-menu:not(.is-leave) .tk-nf").evaluate(el => el.classList.contains("is-bad")), "含控制字符标红");

    // 超过 32 字（绕过 maxlength 粘贴/脚本）
    await page.$eval("#menus .tk-nf-in", el => { el.value = "档".repeat(33); el.dispatchEvent(new Event("input", { bubbles: true })); });
    await page.press("#menus .tk-nf-in", "Enter");
    t.eq(await page.locator("#menus .k-menu:not(.is-leave) .tk-nf-in").count(), 1, "超过 32 字时不应关闭菜单输入框");
    t.ok(await page.locator("#menus .k-menu:not(.is-leave) .tk-nf").evaluate(el => el.classList.contains("is-bad")), "超过 32 字标红");
  },

  "常用设置：世界未生成时游戏规则退回 server.properties，运行中切换后存档落盘前切页回来保持新状态": async t => {
    await t.state({
      stage4: {
        active: true,
        props: { [VAN]: [{ key: "pvp", value: "false" }, { key: "enable-command-block", value: "true" }] },
      },
      inst: { name: VAN, mc: "26.2", status: "running", gamerules: null },
    });
    const page = await t.open(instUrl(VAN, "settings/common"));
    await page.waitForSelector('.st-sw-wrap[data-gr="pvp"] .k-sw');
    t.eq(await page.getAttribute('.st-sw-wrap[data-gr="pvp"] .k-sw', "aria-checked"), "false", "世界未生成时 pvp 应回退 server.properties 的 false");
    t.eq(await page.getAttribute('.st-sw-wrap[data-gr="enable-command-block"] .k-sw', "aria-checked"), "true", "世界未生成时命令方块应回退 server.properties 的 true");

    // 运行中切换 pvp 后（模拟存档尚未落盘，后端仍返回 pvp:"true"），切去控制台再回常用设置应保持刚拨过的 false
    await t.state({ inst: { name: VAN, mc: "1.21.11", status: "running", gamerules: { pvp: "true", "allow-nether": "true", "enable-command-block": "false", "spawn-monsters": "true" } } });
    const p2 = await t.open(instUrl(VAN, "settings/common"));
    await p2.waitForSelector('.st-sw-wrap[data-gr="pvp"] .k-sw');
    await p2.click('.st-sw-wrap[data-gr="pvp"] .k-sw');
    t.eq(await p2.getAttribute('.st-sw-wrap[data-gr="pvp"] .k-sw', "aria-checked"), "false", "当页已切为关");
    await p2.click('.in-tab[data-tab="console"]');
    await p2.waitForSelector(".in-ctb");
    await p2.click('.in-tab[data-tab="settings"]');
    await p2.waitForSelector('.st-sw-wrap[data-gr="pvp"] .k-sw');
    t.eq(await p2.getAttribute('.st-sw-wrap[data-gr="pvp"] .k-sw', "aria-checked"), "false", "存档落盘前切页回来仍应保持关闭状态");
  },

  "音乐共享：仅支持整机录音的系统（Win10）不列程序、禁用单程序采集，默认走整机录音": async t => {
    await t.state({ inst: { name: PACK, status: "running" }, music: { reset: true, cap: "win10", inst: { [PACK]: { bridge: "main" } } } });
    const page = await t.open(instUrl(PACK, "ext/music"));
    await page.waitForSelector(".ex-mus");
    t.eq(await page.locator(".ex-src").count(), 0, "Win10 仅支持整机录音时不应列出程序");
    t.eq(await page.getAttribute('.ex-mus .k-seg[aria-label="采集方式"] .k-seg-opt[data-value="process"]', "aria-disabled"), "true", "单程序采集选项应禁用");
    t.ok((await page.textContent(".ex-mus")).includes("整机"), "界面默认切至整机录音并给出说明");
  },
};
